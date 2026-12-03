package app

import (
	"context"
	"fmt"
	"time"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/scheduler"
)

func (s *VaultService) CreateSchedule(ctx context.Context, sc *domain.Schedule, passphrase string) error {
	conn, err := s.conns.GetByName(ctx, sc.ConnectionName)
	if err != nil {
		return fmt.Errorf("lookup connection %q: %w", sc.ConnectionName, err)
	}
	if len(sc.Databases) == 0 {
		return fmt.Errorf("at least one database must be specified")
	}

	spec, err := scheduler.ParseCron(sc.CronExpr)
	if err != nil {
		return err
	}
	next, err := spec.Next(time.Now().UTC())
	if err != nil {
		return err
	}

	sc.ConnectionID = conn.ID
	sc.Enabled = true
	sc.Encrypted = passphrase != ""
	sc.NextRunAt = &next

	if err := s.schedules.Create(ctx, sc); err != nil {
		return err
	}

	if passphrase != "" && s.scheduleSecrets != nil {
		if err := s.scheduleSecrets.SetSchedulePassphrase(sc.ID, passphrase); err != nil {
			_ = s.schedules.DeleteByName(ctx, sc.Name)
			return fmt.Errorf("store schedule passphrase in keyring: %w", err)
		}
	}
	return nil
}

func (s *VaultService) ListSchedules(ctx context.Context) ([]domain.Schedule, error) {
	return s.schedules.List(ctx)
}

func (s *VaultService) SetScheduleEnabled(ctx context.Context, name string, enabled bool) error {
	sc, err := s.schedules.GetByName(ctx, name)
	if err != nil {
		return err
	}
	var nextPtr *time.Time
	if enabled {
		spec, err := scheduler.ParseCron(sc.CronExpr)
		if err != nil {
			return err
		}
		next, err := spec.Next(time.Now().UTC())
		if err != nil {
			return err
		}
		nextPtr = &next
	}
	return s.schedules.SetEnabled(ctx, name, enabled, nextPtr)
}

func (s *VaultService) DeleteSchedule(ctx context.Context, name string) error {
	sc, err := s.schedules.GetByName(ctx, name)
	if err != nil {
		return err
	}
	if err := s.schedules.DeleteByName(ctx, name); err != nil {
		return err
	}
	if s.scheduleSecrets != nil {
		_ = s.scheduleSecrets.DeleteSchedulePassphrase(sc.ID)
	}
	return nil
}

func (s *VaultService) NewSchedulerRunner() *scheduler.Runner {
	return scheduler.NewRunner(s.schedules, s.scheduleSecrets, func(ctx context.Context, connName string, req domain.ExportRequest) (*domain.BackupRecord, *domain.ExportSummary, error) {
		return s.CreateBackup(ctx, connName, req, nil)
	}, s.logger)
}

func (s *VaultService) RunScheduleNow(ctx context.Context, name string) error {
	sc, err := s.schedules.GetByName(ctx, name)
	if err != nil {
		return err
	}
	return s.NewSchedulerRunner().ExecuteSchedule(ctx, *sc, time.Now().UTC())
}