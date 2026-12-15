package cli

import (
	"fmt"
	"os"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/spf13/cobra"
)

func newRestoreCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	var (
		filePath, connName, targetDB, expectedSHA, passphrase string
		includeTables, excludeTables                          []string
		force                                                 bool
	)

	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore a .mvault, .sql.gz, or .sql backup into MySQL",
		RunE: func(cmd *cobra.Command, args []string) error {
			req := domain.RestoreRequest{
				FilePath:       filePath,
				TargetDB:       targetDB,
				IncludeTables:  includeTables,
				ExcludeTables:  excludeTables,
				ForceOverwrite: force,
				ExpectedSHA256: expectedSHA,
			}

			preflight, err := svc.PreflightRestore(cmd.Context(), connName, req)
			if err != nil {
				return err
			}

			pass := passphrase
			if pass == "" {
				pass = os.Getenv("MYSQLVAULT_PASSPHRASE")
			}
			if preflight.Encrypted && pass == "" {
				pass, err = promptSecret("Archive decryption passphrase: ", p.ErrOut)
				if err != nil {
					return err
				}
			}
			req.Passphrase = pass

			summary, err := svc.RestoreBackup(cmd.Context(), connName, req, nil)
			if err != nil {
				return err
			}

			if p.JSONOut {
				return p.PrintJSON(summary)
			}
			fmt.Fprintf(p.Out, "Restore completed from %s\n", summary.FilePath)
			fmt.Fprintf(p.Out, "  Databases:   %s\n", joinOrDash(summary.RestoredDatabases))
			fmt.Fprintf(p.Out, "  Statements:  %d executed in %s\n", summary.StatementsExecuted, summary.Duration.Round(10_000_000))
			return nil
		},
	}

	cmd.Flags().StringVar(&filePath, "file", "", "Path to backup file (.mvault, .sql.gz, .sql) (required)")
	cmd.Flags().StringVar(&connName, "conn", "", "Target saved connection name (required)")
	cmd.Flags().StringVar(&targetDB, "target-db", "", "Optional target database name remap (single-DB backups only)")
	cmd.Flags().StringSliceVar(&includeTables, "tables", nil, "Only restore specific table(s) from the archive (repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&excludeTables, "exclude-tables", nil, "Skip specific table(s) during restore (repeatable or comma-separated)")
	cmd.Flags().BoolVar(&force, "force", false, "Allow overwriting existing target database(s)")
	cmd.Flags().StringVar(&expectedSHA, "sha256", "", "Expected SHA-256 checksum to verify before restore")
	cmd.Flags().StringVar(&passphrase, "passphrase", "", "Decryption passphrase for encrypted .mvault archives")
	_ = cmd.MarkFlagRequired("file")
	_ = cmd.MarkFlagRequired("conn")

	return cmd
}
