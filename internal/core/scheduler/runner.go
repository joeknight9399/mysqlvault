package scheduler

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/security/keyring"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

type BackupExecutor func(ctx context.Context, connName string, req domain.ExportRequest) (*domain.BackupRecord, *domain.ExportSummary, error)

type Runner struct {
	repo    *sqlite.ScheduleRepository
	secrets keyring.SchedulePassphraseStore
	exec    BackupExecutor
	logger  *slog.Logger

	runningMu sync.Mutex
	inFlight  map[string]bool
}

func NewRunner(
	repo *sqlite.ScheduleRepository,
	secrets keyring.SchedulePassphraseStore,
	exec BackupExecutor,
	logger *slog.Logger,
) *Runner {
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		repo:     repo,
		secrets:  secrets,
		exec:     exec,
		logger:   logger,
		inFlight: make(map[string]bool),
	}
}

// Start polls enabled schedules every 30 seconds until ctx is cancelled.
func (r *Runner) Start(ctx context.Context) {
	r.Tick(ctx, time.Now().UTC())
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			r.Tick(ctx, now.UTC())
		}
	}
}

func (r *Runner) Tick(ctx context.Context, now time.Time) {
	schedules, err := r.repo.List(ctx)
	if err != nil {
		r.logger.Error("list schedules failed", "err", err)
		return
	}

	for _, sc := range schedules {
		if !sc.Enabled {
			continue
		}
		if sc.NextRunAt != nil && !now.Before(*sc.NextRunAt) {
			go r.ExecuteSchedule(ctx, sc, now)
		}
	}
}

func (r *Runner) ExecuteSchedule(ctx context.Context, sc domain.Schedule, startedAt time.Time) error {
	r.runningMu.Lock()
	if r.inFlight[sc.ID] {
		r.runningMu.Unlock()
		return nil
	}
	r.inFlight[sc.ID] = true
	r.runningMu.Unlock()

	defer func() {
		r.runningMu.Lock()
		delete(r.inFlight, sc.ID)
		r.runningMu.Unlock()
	}()

	var pass string
	if sc.Encrypted {
		if r.secrets != nil {
			pass, _ = r.secrets.GetSchedulePassphrase(sc.ID)
		}
		if pass == "" {
			pass = os.Getenv("MYSQLVAULT_PASSPHRASE")
		}
	}

	_, _, runErr := r.exec(ctx, sc.ConnectionName, domain.ExportRequest{
		Databases:  sc.Databases,
		Format:     sc.Format,
		OutputDir:  sc.OutputDir,
		Passphrase: pass,
	})

	var nextPtr *time.Time
	if spec, err := ParseCron(sc.CronExpr); err == nil {
		if next, err := spec.Next(time.Now().UTC()); err == nil {
			nextPtr = &next
		}
	}

	if runErr != nil {
		r.logger.Error("scheduled backup failed", "schedule", sc.Name, "err", runErr)
		_ = r.repo.UpdateRunState(context.Background(), sc.ID, startedAt, nextPtr, "failed", runErr.Error())
		return runErr
	}

	_ = r.repo.UpdateRunState(context.Background(), sc.ID, startedAt, nextPtr, "success", "")

	pruned, pruneErr := r.repo.PruneBackups(context.Background(), sc.ConnectionName, sc.KeepLast, sc.MaxAgeDays, time.Now().UTC())
	if pruneErr != nil {
		r.logger.Warn("retention pruning warning", "schedule", sc.Name, "err", pruneErr)
	} else if pruned > 0 {
		r.logger.Info("retention pruned expired backups", "schedule", sc.Name, "pruned_count", pruned)
	}
	return nil
}