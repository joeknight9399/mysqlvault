package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mysqlvault/mysqlvault/internal/core/backup"
	"github.com/mysqlvault/mysqlvault/internal/core/compat"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/restore"
	"github.com/mysqlvault/mysqlvault/internal/core/verify"
	"github.com/mysqlvault/mysqlvault/internal/security/keyring"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

type VaultService struct {
	stateDB         *sql.DB
	conns           *sqlite.ConnectionRepository
	history         *sqlite.BackupHistoryRepository
	schedules       *sqlite.ScheduleRepository
	queryHistory    *sqlite.QueryHistoryRepository
	secrets         keyring.SecretStore
	scheduleSecrets keyring.SchedulePassphraseStore
	driver          backup.BackupDriver
	logger          *slog.Logger

	locksMu   sync.Mutex
	connLocks map[string]*sync.Mutex

	poolsMu sync.Mutex
	pools   map[string]*sql.DB
}

func NewVaultService(stateDB *sql.DB, secrets keyring.SecretStore, logger *slog.Logger) *VaultService {
	if logger == nil {
		logger = slog.Default()
	}
	return &VaultService{
		stateDB:         stateDB,
		conns:           sqlite.NewConnectionRepository(stateDB),
		history:         sqlite.NewBackupHistoryRepository(stateDB),
		schedules:       sqlite.NewScheduleRepository(stateDB),
		queryHistory:    sqlite.NewQueryHistoryRepository(stateDB),
		secrets:         secrets,
		scheduleSecrets: keyring.NewOSKeyringScheduleStore(),
		driver:          backup.NewNativeGoDriver(),
		logger:          logger,
		connLocks:       make(map[string]*sync.Mutex),
		pools:           make(map[string]*sql.DB),
	}
}

func (s *VaultService) WithScheduleSecretStore(store keyring.SchedulePassphraseStore) {
	s.scheduleSecrets = store
}

// Close releases any cached interactive MySQL connection pools.
func (s *VaultService) Close() {
	s.poolsMu.Lock()
	defer s.poolsMu.Unlock()
	for k, db := range s.pools {
		_ = db.Close()
		delete(s.pools, k)
	}
}

func (s *VaultService) evictConnectionPools(connID string) {
	prefix := connID + "\x00"
	s.poolsMu.Lock()
	defer s.poolsMu.Unlock()
	for k, db := range s.pools {
		if strings.HasPrefix(k, prefix) {
			_ = db.Close()
			delete(s.pools, k)
		}
	}
}

// getPooledDB returns a warm, reusable *sql.DB pool for interactive SQL console & schema browsing.
func (s *VaultService) getPooledDB(ctx context.Context, connName, dbName string) (*domain.Connection, *sql.DB, error) {
	conn, err := s.conns.GetByName(ctx, connName)
	if err != nil {
		return nil, nil, err
	}

	targetDB := strings.TrimSpace(dbName)
	if targetDB == "" {
		targetDB = conn.DefaultDB
	}
	poolKey := conn.ID + "\x00" + targetDB

	s.poolsMu.Lock()
	if existing, ok := s.pools[poolKey]; ok {
		s.poolsMu.Unlock()
		return conn, existing, nil
	}
	s.poolsMu.Unlock()

	pw, err := s.secrets.GetConnectionPassword(conn.ID)
	if err != nil {
		pw = ""
	}

	db, err := compat.OpenMySQLPool(*conn, pw, targetDB)
	if err != nil {
		return nil, nil, err
	}

	s.poolsMu.Lock()
	if existing, ok := s.pools[poolKey]; ok {
		s.poolsMu.Unlock()
		_ = db.Close()
		return conn, existing, nil
	}
	s.pools[poolKey] = db
	s.poolsMu.Unlock()

	return conn, db, nil
}

func (s *VaultService) lockConnection(connID string) func() {
	s.locksMu.Lock()
	mu, ok := s.connLocks[connID]
	if !ok {
		mu = &sync.Mutex{}
		s.connLocks[connID] = mu
	}
	s.locksMu.Unlock()

	mu.Lock()
	return mu.Unlock
}

func (s *VaultService) AddConnection(ctx context.Context, conn *domain.Connection, password string, skipTest bool) (*domain.CompatReport, error) {
	var report *domain.CompatReport
	if !skipTest {
		db, err := compat.OpenMySQL(ctx, *conn, password)
		if err != nil {
			return nil, err
		}
		defer db.Close()

		report, err = compat.InspectServer(ctx, db)
		if err != nil {
			return nil, err
		}
		conn.LastMySQLVersion = report.RawVersion
	}

	if err := s.conns.Create(ctx, conn); err != nil {
		return nil, err
	}

	if password != "" {
		if err := s.secrets.SetConnectionPassword(conn.ID, password); err != nil {
			_ = s.conns.DeleteByName(ctx, conn.Name)
			return nil, fmt.Errorf("store password in OS keyring: %w", err)
		}
	}

	s.logger.Info("connection added", "name", conn.Name, "host", conn.Host, "port", conn.Port)
	return report, nil
}

func (s *VaultService) TestConnection(ctx context.Context, name string) (*domain.Connection, *domain.CompatReport, error) {
	conn, db, err := s.openConnectionByName(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()

	report, err := compat.InspectServer(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	_ = s.conns.UpdateVersion(ctx, conn.ID, report.RawVersion)
	conn.LastMySQLVersion = report.RawVersion
	return conn, report, nil
}

func (s *VaultService) ListConnections(ctx context.Context) ([]domain.Connection, error) {
	return s.conns.List(ctx)
}

func (s *VaultService) RemoveConnection(ctx context.Context, name string) error {
	conn, err := s.conns.GetByName(ctx, name)
	if err != nil {
		return err
	}
	s.evictConnectionPools(conn.ID)
	if err := s.conns.DeleteByName(ctx, name); err != nil {
		return err
	}
	_ = s.secrets.DeleteConnectionPassword(conn.ID)
	s.logger.Info("connection removed", "name", name)
	return nil
}

func (s *VaultService) ListDatabases(ctx context.Context, connName string) ([]domain.DatabaseInfo, error) {
	_, db, err := s.getPooledDB(ctx, connName, "")
	if err != nil {
		return nil, err
	}
	return compat.DiscoverDatabases(ctx, db)
}

func (s *VaultService) CreateBackup(
	ctx context.Context,
	connName string,
	req domain.ExportRequest,
	progress chan<- domain.ProgressEvent,
) (*domain.BackupRecord, *domain.ExportSummary, error) {
	conn, db, err := s.openConnectionByName(ctx, connName)
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()

	unlock := s.lockConnection(conn.ID)
	defer unlock()

	if req.Format == "" {
		req.Format = domain.FormatMVault
	}

	rec := &domain.BackupRecord{
		ConnectionID:   conn.ID,
		ConnectionName: conn.Name,
		Databases:      req.Databases,
		Format:         req.Format,
		Encrypted:      req.Format == domain.FormatMVault && req.Passphrase != "",
		Status:         domain.StatusRunning,
	}
	if err := s.history.Create(ctx, rec); err != nil {
		return nil, nil, fmt.Errorf("create history record: %w", err)
	}

	summary, err := backup.RunExportToFile(ctx, s.driver, db, req, progress)
	if err != nil {
		status := domain.StatusFailed
		if errors.Is(err, context.Canceled) {
			status = domain.StatusCancelled
		}
		_ = s.history.MarkFailure(context.Background(), rec.ID, status, err.Error())
		return rec, nil, err
	}

	_ = s.history.MarkSuccess(context.Background(), rec.ID, summary)
	saved, _ := s.history.GetByID(context.Background(), rec.ID)
	if saved != nil {
		rec = saved
	}
	s.logger.Info("backup completed", "id", rec.ID, "file", summary.FilePath, "bytes", summary.FileSizeBytes)
	return rec, summary, nil
}

func (s *VaultService) PreflightRestore(ctx context.Context, connName string, req domain.RestoreRequest) (*domain.RestorePreflightReport, error) {
	var db *sql.DB
	if connName != "" {
		var err error
		_, db, err = s.openConnectionByName(ctx, connName)
		if err != nil {
			return nil, err
		}
		defer db.Close()
	}
	return restore.PreflightRestore(ctx, db, req)
}

func (s *VaultService) RestoreBackup(
	ctx context.Context,
	connName string,
	req domain.RestoreRequest,
	progress chan<- domain.ProgressEvent,
) (*domain.RestoreSummary, error) {
	conn, db, err := s.openConnectionByName(ctx, connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	unlock := s.lockConnection(conn.ID)
	defer unlock()

	summary, err := restore.RestoreFromFile(ctx, db, req, progress)
	if err != nil {
		return nil, err
	}
	s.logger.Info("restore completed", "connection", conn.Name, "file", req.FilePath, "statements", summary.StatementsExecuted)
	return summary, nil
}

func (s *VaultService) VerifyBackup(
	ctx context.Context,
	connName string,
	req verify.VerifyRequest,
	progress chan<- domain.ProgressEvent,
) (*verify.VerifyReport, error) {
	absPath, err := filepath.Abs(req.FilePath)
	if err == nil {
		req.FilePath = absPath
	}

	var report *verify.VerifyReport
	if req.TestRestore {
		if connName == "" {
			return nil, fmt.Errorf("%w: --conn is required when using --test-restore", domain.ErrConnectionFailed)
		}
		conn, db, err := s.openConnectionByName(ctx, connName)
		if err != nil {
			return nil, err
		}
		defer db.Close()

		unlock := s.lockConnection(conn.ID)
		defer unlock()

		report, err = verify.VerifyTier2Sandbox(ctx, db, req, progress)
		if err != nil {
			_ = s.history.UpdateVerificationByPath(context.Background(), req.FilePath, "failed: "+err.Error())
			return nil, err
		}
	} else {
		report, err = verify.VerifyTier1(ctx, req)
		if err != nil {
			_ = s.history.UpdateVerificationByPath(context.Background(), req.FilePath, "failed: "+err.Error())
			return nil, err
		}
	}

	_ = s.history.UpdateVerificationByPath(context.Background(), req.FilePath, "verified ("+report.Tier+")")
	return report, nil
}

func (s *VaultService) ListHistory(ctx context.Context, limit int) ([]domain.BackupRecord, error) {
	return s.history.List(ctx, limit)
}

func (s *VaultService) GetHistoryRecord(ctx context.Context, id string) (*domain.BackupRecord, error) {
	return s.history.GetByID(ctx, id)
}

func (s *VaultService) openConnectionByName(ctx context.Context, name string) (*domain.Connection, *sql.DB, error) {
	conn, err := s.conns.GetByName(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	pw, err := s.secrets.GetConnectionPassword(conn.ID)
	if err != nil {
		pw = ""
	}
	db, err := compat.OpenMySQL(ctx, *conn, pw)
	if err != nil {
		return nil, nil, err
	}
	return conn, db, nil
}
