package cli

import (
	"fmt"
	"os"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/spf13/cobra"
)

func newScheduleCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schedule",
		Short: "Manage automated cron backup schedules and retention policies",
	}

	var (
		name, connName, cronExpr, formatStr, outDir, passphrase string
		databases                                               []string
		keepLast, maxAgeDays                                    int
		encrypt                                                 bool
	)

	addCmd := &cobra.Command{
		Use:   "add",
		Short: "Create a recurring backup schedule with retention rules",
		RunE: func(cmd *cobra.Command, args []string) error {
			pass := passphrase
			if pass == "" {
				pass = os.Getenv("MYSQLVAULT_PASSPHRASE")
			}
			if encrypt && pass == "" {
				var err error
				pass, err = promptSecret("Schedule encryption passphrase: ", p.ErrOut)
				if err != nil {
					return err
				}
			}

			sc := &domain.Schedule{
				Name:           name,
				ConnectionName: connName,
				Databases:      databases,
				CronExpr:       cronExpr,
				Format:         domain.BackupFormat(formatStr),
				OutputDir:      outDir,
				KeepLast:       keepLast,
				MaxAgeDays:     maxAgeDays,
			}
			if err := svc.CreateSchedule(cmd.Context(), sc, pass); err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(sc)
			}
			fmt.Fprintf(p.Out, "Created schedule %q (%s) -> next run UTC: %s\n",
				sc.Name, sc.CronExpr, sc.NextRunAt.Format("2006-01-02 15:04"))
			return nil
		},
	}
	addCmd.Flags().StringVar(&name, "name", "", "Unique schedule name (required)")
	addCmd.Flags().StringVar(&connName, "conn", "", "Saved connection name (required)")
	addCmd.Flags().StringSliceVar(&databases, "db", nil, "Database(s) to back up (required)")
	addCmd.Flags().StringVar(&cronExpr, "cron", "0 2 * * *", "Cron schedule (e.g. '0 2 * * *' or '@daily')")
	addCmd.Flags().StringVar(&formatStr, "format", "mvault", "Archive format: mvault, sql.gz, sql")
	addCmd.Flags().StringVar(&outDir, "out", "", "Destination directory")
	addCmd.Flags().IntVar(&keepLast, "keep-last", 7, "Retain the N most recent successful backups (0 = unlimited)")
	addCmd.Flags().IntVar(&maxAgeDays, "max-age-days", 30, "Prune successful backups older than N days (0 = unlimited)")
	addCmd.Flags().BoolVar(&encrypt, "encrypt", false, "Encrypt scheduled .mvault backups")
	addCmd.Flags().StringVar(&passphrase, "passphrase", "", "Encryption passphrase stored in OS keyring")
	_ = addCmd.MarkFlagRequired("name")
	_ = addCmd.MarkFlagRequired("conn")
	_ = addCmd.MarkFlagRequired("db")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List configured backup schedules",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := svc.ListSchedules(cmd.Context())
			if err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(list)
			}
			if len(list) == 0 {
				fmt.Fprintln(p.Out, "No schedules configured.")
				return nil
			}
			tw := p.NewTabWriter()
			fmt.Fprintln(tw, "NAME\tCONNECTION\tCRON\tRETENTION\tENABLED\tNEXT RUN (UTC)\tLAST STATUS")
			for _, s := range list {
				nextStr := "-"
				if s.NextRunAt != nil && s.Enabled {
					nextStr = s.NextRunAt.Format("2006-01-02 15:04")
				}
				status := s.LastStatus
				if status == "" {
					status = "-"
				}
				ret := fmt.Sprintf("last:%d / %dd", s.KeepLast, s.MaxAgeDays)
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%s\t%s\n",
					s.Name, s.ConnectionName, s.CronExpr, ret, s.Enabled, nextStr, status)
			}
			return tw.Flush()
		},
	}

	enableCmd := &cobra.Command{
		Use:   "enable <name>",
		Short: "Enable a paused backup schedule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.SetScheduleEnabled(cmd.Context(), args[0], true); err != nil {
				return err
			}
			fmt.Fprintf(p.Out, "Enabled schedule %q\n", args[0])
			return nil
		},
	}

	disableCmd := &cobra.Command{
		Use:   "disable <name>",
		Short: "Pause a backup schedule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.SetScheduleEnabled(cmd.Context(), args[0], false); err != nil {
				return err
			}
			fmt.Fprintf(p.Out, "Disabled schedule %q\n", args[0])
			return nil
		},
	}

	runCmd := &cobra.Command{
		Use:   "run <name>",
		Short: "Trigger an immediate execution of a saved schedule and apply retention",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.RunScheduleNow(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(p.Out, "Schedule %q completed successfully.\n", args[0])
			return nil
		},
	}

	removeCmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Delete a backup schedule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.DeleteSchedule(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(p.Out, "Removed schedule %q\n", args[0])
			return nil
		},
	}

	cmd.AddCommand(addCmd, listCmd, enableCmd, disableCmd, runCmd, removeCmd)
	return cmd
}

func newDaemonCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	return &cobra.Command{
		Use:   "daemon",
		Short: "Run the foreground backup scheduler daemon (suitable for systemd/launchd)",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(p.ErrOut, "MySQLVault scheduler daemon started (press Ctrl+C to stop)...")
			svc.NewSchedulerRunner().Start(cmd.Context())
			fmt.Fprintln(p.ErrOut, "MySQLVault scheduler daemon stopped.")
			return nil
		},
	}
}