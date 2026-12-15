package gui

import (
	"context"
	"os"
	"sync"

	"github.com/google/uuid"
	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/verify"
	"github.com/mysqlvault/mysqlvault/internal/storage/fs"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type JobCompletionEvent struct {
	JobID   string `json:"job_id"`
	Kind    string `json:"kind"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	Payload any    `json:"payload,omitempty"`
}

type JobProgressPayload struct {
	JobID string `json:"job_id"`
	Kind  string `json:"kind"`
	domain.ProgressEvent
}

type DesktopBridge struct {
	ctx context.Context
	svc *app.VaultService

	jobsMu     sync.Mutex
	activeJobs map[string]context.CancelFunc
}

func NewDesktopBridge(svc *app.VaultService) *DesktopBridge {
	return &DesktopBridge{
		svc:        svc,
		activeJobs: make(map[string]context.CancelFunc),
	}
}

func (b *DesktopBridge) Startup(ctx context.Context) {
	b.ctx = ctx
}

func (b *DesktopBridge) opContext() context.Context {
	if b.ctx != nil {
		return b.ctx
	}
	return context.Background()
}

func (b *DesktopBridge) emit(eventName string, data any) {
	if b.ctx != nil {
		runtime.EventsEmit(b.ctx, eventName, data)
	}
}

func (b *DesktopBridge) registerJob() (string, context.Context) {
	jobID := uuid.NewString()
	ctx, cancel := context.WithCancel(b.opContext())
	b.jobsMu.Lock()
	b.activeJobs[jobID] = cancel
	b.jobsMu.Unlock()
	return jobID, ctx
}

func (b *DesktopBridge) finishJob(jobID string) {
	b.jobsMu.Lock()
	cancel, ok := b.activeJobs[jobID]
	delete(b.activeJobs, jobID)
	b.jobsMu.Unlock()
	if ok {
		cancel()
	}
}

func (b *DesktopBridge) CancelJob(jobID string) bool {
	b.jobsMu.Lock()
	cancel, ok := b.activeJobs[jobID]
	b.jobsMu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// --- Settings & Native File Dialogs ---

func (b *DesktopBridge) GetDefaultBackupDir() (string, error) {
	return fs.DefaultBackupDir()
}

func (b *DesktopBridge) SelectBackupDirectory() (string, error) {
	if b.ctx == nil {
		return fs.DefaultBackupDir()
	}
	return runtime.OpenDirectoryDialog(b.ctx, runtime.OpenDialogOptions{
		Title: "Select Backup Destination Folder",
	})
}

func (b *DesktopBridge) SelectBackupFile() (string, error) {
	if b.ctx == nil {
		return "", nil
	}
	return runtime.OpenFileDialog(b.ctx, runtime.OpenDialogOptions{
		Title: "Select MySQLVault Backup File",
		Filters: []runtime.FileFilter{
			{DisplayName: "MySQLVault Backups (*.mvault, *.sql.gz, *.sql)", Pattern: "*.mvault;*.sql.gz;*.sql"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
}

func (b *DesktopBridge) SaveQueryExportFile(defaultFilename, content string) (string, error) {
	if b.ctx == nil {
		return "", nil
	}
	targetPath, err := runtime.SaveFileDialog(b.ctx, runtime.SaveDialogOptions{
		Title:           "Export Query Results",
		DefaultFilename: defaultFilename,
		Filters: []runtime.FileFilter{
			{DisplayName: "Data Files (*.csv, *.json, *.sql)", Pattern: "*.csv;*.json;*.sql"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || targetPath == "" {
		return "", err
	}
	if err := os.WriteFile(targetPath, []byte(content), 0o640); err != nil {
		return "", err
	}
	return targetPath, nil
}

// --- Connection & Schema Discovery ---

func (b *DesktopBridge) ListConnections() ([]domain.Connection, error) {
	return b.svc.ListConnections(b.opContext())
}

func (b *DesktopBridge) AddConnection(conn domain.Connection, password string, skipTest bool) (*domain.CompatReport, error) {
	return b.svc.AddConnection(b.opContext(), &conn, password, skipTest)
}

func (b *DesktopBridge) TestConnection(name string) (*domain.CompatReport, error) {
	_, report, err := b.svc.TestConnection(b.opContext(), name)
	return report, err
}

func (b *DesktopBridge) RemoveConnection(name string) error {
	return b.svc.RemoveConnection(b.opContext(), name)
}

func (b *DesktopBridge) ListDatabases(connName string) ([]domain.DatabaseInfo, error) {
	return b.svc.ListDatabases(b.opContext(), connName)
}

func (b *DesktopBridge) ListTables(connName, dbName string) ([]domain.TableInfo, error) {
	return b.svc.ListTables(b.opContext(), connName, dbName)
}

func (b *DesktopBridge) DescribeTable(connName, dbName, tableName string) ([]domain.ColumnInfo, error) {
	return b.svc.DescribeTable(b.opContext(), connName, dbName, tableName)
}

func (b *DesktopBridge) BrowseTable(connName string, req domain.TableBrowseRequest) (*domain.TableBrowseResult, error) {
	return b.svc.BrowseTable(b.opContext(), connName, req)
}

func (b *DesktopBridge) ApplyTableMutations(connName string, req domain.TableMutationRequest) (*domain.TableMutationResult, error) {
	return b.svc.ApplyTableMutations(b.opContext(), connName, req)
}

func (b *DesktopBridge) ExecuteQuery(connName string, req domain.QueryRequest) (*domain.QueryResult, error) {
	return b.svc.ExecuteQuery(b.opContext(), connName, req)
}

func (b *DesktopBridge) ListQueryHistory(connName string, savedOnly bool, limit int) ([]domain.QueryHistoryEntry, error) {
	return b.svc.ListQueryHistory(b.opContext(), connName, savedOnly, limit)
}

func (b *DesktopBridge) ToggleSaveQuery(id string, saved bool, title string) error {
	return b.svc.ToggleSaveQuery(b.opContext(), id, saved, title)
}

func (b *DesktopBridge) DeleteQueryHistory(id string) error {
	return b.svc.DeleteQueryHistory(b.opContext(), id)
}

func (b *DesktopBridge) ClearQueryHistory(connName string) error {
	return b.svc.ClearQueryHistory(b.opContext(), connName)
}

// --- Asynchronous Backup & Restore ---

func (b *DesktopBridge) StartBackup(connName string, req domain.ExportRequest) string {
	jobID, ctx := b.registerJob()

	go func() {
		defer b.finishJob(jobID)

		progressCh := make(chan domain.ProgressEvent, 16)
		doneForward := make(chan struct{})
		go func() {
			defer close(doneForward)
			for ev := range progressCh {
				b.emit("job:progress", JobProgressPayload{
					JobID:         jobID,
					Kind:          "backup",
					ProgressEvent: ev,
				})
			}
		}()

		rec, summary, err := b.svc.CreateBackup(ctx, connName, req, progressCh)
		close(progressCh)
		<-doneForward

		if err != nil {
			status := "failed"
			if ctx.Err() != nil {
				status = "cancelled"
			}
			b.emit("job:completed", JobCompletionEvent{
				JobID:   jobID,
				Kind:    "backup",
				Status:  status,
				Message: err.Error(),
				Payload: rec,
			})
			return
		}

		b.emit("job:completed", JobCompletionEvent{
			JobID:   jobID,
			Kind:    "backup",
			Status:  "success",
			Message: "Backup completed successfully",
			Payload: summary,
		})
	}()

	return jobID
}

func (b *DesktopBridge) PreflightRestore(connName string, req domain.RestoreRequest) (*domain.RestorePreflightReport, error) {
	return b.svc.PreflightRestore(b.opContext(), connName, req)
}

func (b *DesktopBridge) StartRestore(connName string, req domain.RestoreRequest) string {
	jobID, ctx := b.registerJob()

	go func() {
		defer b.finishJob(jobID)

		progressCh := make(chan domain.ProgressEvent, 16)
		doneForward := make(chan struct{})
		go func() {
			defer close(doneForward)
			for ev := range progressCh {
				b.emit("job:progress", JobProgressPayload{
					JobID:         jobID,
					Kind:          "restore",
					ProgressEvent: ev,
				})
			}
		}()

		summary, err := b.svc.RestoreBackup(ctx, connName, req, progressCh)
		close(progressCh)
		<-doneForward

		if err != nil {
			status := "failed"
			if ctx.Err() != nil {
				status = "cancelled"
			}
			b.emit("job:completed", JobCompletionEvent{
				JobID:   jobID,
				Kind:    "restore",
				Status:  status,
				Message: err.Error(),
			})
			return
		}

		b.emit("job:completed", JobCompletionEvent{
			JobID:   jobID,
			Kind:    "restore",
			Status:  "success",
			Message: "Database restore completed",
			Payload: summary,
		})
	}()

	return jobID
}

// --- Verification & History ---

func (b *DesktopBridge) VerifyBackup(connName string, req verify.VerifyRequest) (*verify.VerifyReport, error) {
	return b.svc.VerifyBackup(b.opContext(), connName, req, nil)
}

func (b *DesktopBridge) ListHistory(limit int) ([]domain.BackupRecord, error) {
	return b.svc.ListHistory(b.opContext(), limit)
}

// --- Schedules & Retention ---

func (b *DesktopBridge) ListSchedules() ([]domain.Schedule, error) {
	return b.svc.ListSchedules(b.opContext())
}

func (b *DesktopBridge) CreateSchedule(sc domain.Schedule, passphrase string) error {
	return b.svc.CreateSchedule(b.opContext(), &sc, passphrase)
}

func (b *DesktopBridge) SetScheduleEnabled(name string, enabled bool) error {
	return b.svc.SetScheduleEnabled(b.opContext(), name, enabled)
}

func (b *DesktopBridge) RunScheduleNow(name string) error {
	return b.svc.RunScheduleNow(b.opContext(), name)
}

func (b *DesktopBridge) DeleteSchedule(name string) error {
	return b.svc.DeleteSchedule(b.opContext(), name)
}
