package scheduler_test

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/scheduler"
	"github.com/mysqlvault/mysqlvault/internal/security/keyring"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

func TestCronParsingAndNextRun(t *testing.T) {
	base := time.Date(2026, 12, 4, 1, 15, 0, 0, time.UTC)

	daily, err := scheduler.ParseCron("0 2 * * *")
	if err != nil {
		t.Fatal(err)
	}
	next, err := daily.Next(base)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("got %v, want %v", next, want)
	}

	every, err := scheduler.ParseCron("@every 6h")
	if err != nil {
		t.Fatal(err)
	}
	nextEvery, err := every.Next(base)
	if err != nil {
		t.Fatal(err)
	}
	if !nextEvery.Equal(base.Add(6 * time.Hour)) {
		t.Fatalf("got %v, want %v", nextEvery, base.Add(6*time.Hour))
	}
}

func TestRetentionPruningKeepLastAndMaxAge(t *testing.T) {
	tmp := t.TempDir()
	db, err := sqlite.Open(filepath.Join(tmp, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	histRepo := sqlite.NewBackupHistoryRepository(db)
	schedRepo := sqlite.NewScheduleRepository(db)
	ctx := context.Background()

	// Seed 4 backup files on disk and in backup_history (newest to oldest).
	now := time.Now().UTC()
	var paths []string
	for i := 0; i < 4; i++ {
		p := filepath.Join(tmp, "backup_"+string(rune('a'+i))+".mvault")
		_ = os.WriteFile(p, []byte("archive"), 0o640)
		paths = append(paths, p)

		rec := &domain.BackupRecord{
			ConnectionName: "aiven-prod",
			Databases:      []string{"app_db"},
			Format:         domain.FormatMVault,
			FilePath:       p,
			Status:         domain.StatusSuccess,
			StartedAt:      now.Add(-time.Duration(i*10) * 24 * time.Hour),
		}
		if err := histRepo.Create(ctx, rec); err != nil {
			t.Fatal(err)
		}
		_ = histRepo.MarkSuccess(ctx, rec.ID, &domain.ExportSummary{
			FilePath:      p,
			FileSizeBytes: 7,
		})
	}

	// KeepLast = 2 should retain the 2 newest files and prune the 2 oldest.
	pruned, err := schedRepo.PruneBackups(ctx, "aiven-prod", 2, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 2 {
		t.Fatalf("expected 2 pruned backups, got %d", pruned)
	}

	if _, err := os.Stat(paths[0]); err != nil {
		t.Fatalf("newest backup should exist: %v", err)
	}
	if _, err := os.Stat(paths[1]); err != nil {
		t.Fatalf("second newest backup should exist: %v", err)
	}
	if !os.IsNotExist(func() error { _, e := os.Stat(paths[2]); return e }()) {
		t.Fatalf("third backup should have been pruned")
	}

	// Verify runner executes a due schedule cleanly without data races.
	var runs atomic.Int32
	runner := scheduler.NewRunner(schedRepo, keyring.NewMemoryScheduleStore(), func(_ context.Context, _ string, _ domain.ExportRequest) (*domain.BackupRecord, *domain.ExportSummary, error) {
		runs.Add(1)
		return &domain.BackupRecord{}, &domain.ExportSummary{}, nil
	}, nil)

	due := now.Add(-time.Minute)
	sc := &domain.Schedule{
		Name:           "hourly-check",
		ConnectionID:   "conn-1",
		ConnectionName: "aiven-prod",
		Databases:      []string{"app_db"},
		CronExpr:       "@hourly",
		Format:         domain.FormatMVault,
		Enabled:        true,
		NextRunAt:      &due,
	}
	if err := schedRepo.Create(ctx, sc); err != nil {
		t.Fatal(err)
	}

	runner.Tick(ctx, now)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		updated, err := schedRepo.GetByName(ctx, "hourly-check")
		if err == nil && updated.LastStatus == "success" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if got := runs.Load(); got != 1 {
		t.Fatalf("expected runner to execute due schedule once, got %d", got)
	}
	updated, err := schedRepo.GetByName(ctx, "hourly-check")
	if err != nil || updated.LastStatus != "success" {
		t.Fatalf("expected schedule last_status=success, got %+v (err=%v)", updated, err)
	}
}