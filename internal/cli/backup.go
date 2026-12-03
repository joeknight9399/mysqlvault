package cli

import (
	"fmt"
	"os"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/spf13/cobra"
)

func newBackupCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Create database backups",
	}

	var (
		connName, formatStr, outDir, fileName, passphrase string
		databases                                         []string
		encrypt                                           bool
	)

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a streaming backup in .mvault, .sql.gz, or .sql format",
		RunE: func(cmd *cobra.Command, args []string) error {
			format := domain.BackupFormat(formatStr)
			pass := passphrase
			if pass == "" {
				pass = os.Getenv("MYSQLVAULT_PASSPHRASE")
			}
			if encrypt && format != domain.FormatMVault {
				return fmt.Errorf("--encrypt is only supported with --format mvault")
			}
			if (encrypt || format == domain.FormatMVault && pass != "") && pass == "" {
				var err error
				pass, err = promptSecret("Archive encryption passphrase: ", p.ErrOut)
				if err != nil {
					return err
				}
				confirm, err := promptSecret("Confirm passphrase: ", p.ErrOut)
				if err != nil {
					return err
				}
				if pass != confirm {
					return fmt.Errorf("passphrases do not match")
				}
			}

			progressCh := make(chan domain.ProgressEvent, 16)
			donePrint := make(chan struct{})
			go func() {
				defer close(donePrint)
				for ev := range progressCh {
					if !p.JSONOut && ev.CurrentObject != "" {
						fmt.Fprintf(p.ErrOut, "\r[%3.0f%%] %s.%s (%d/%d tables, %d rows)...",
							ev.Percent, ev.CurrentDatabase, ev.CurrentObject, ev.TablesDone, ev.TablesTotal, ev.RowsProcessed)
					}
				}
				if !p.JSONOut {
					fmt.Fprintln(p.ErrOut)
				}
			}()

			rec, summary, err := svc.CreateBackup(cmd.Context(), connName, domain.ExportRequest{
				Databases:  databases,
				Format:     format,
				OutputDir:  outDir,
				FileName:   fileName,
				Passphrase: pass,
			}, progressCh)
			close(progressCh)
			<-donePrint

			if err != nil {
				return err
			}

			if p.JSONOut {
				return p.PrintJSON(map[string]any{"record": rec, "summary": summary})
			}

			fmt.Fprintf(p.Out, "Backup succeeded: %s\n", summary.FilePath)
			fmt.Fprintf(p.Out, "  Backup ID:     %s\n", rec.ID)
			fmt.Fprintf(p.Out, "  Format:        %s (encrypted: %v)\n", summary.Format, summary.Encrypted)
			fmt.Fprintf(p.Out, "  Tables/Rows:   %d tables, %d rows\n", summary.TablesExported, summary.RowsExported)
			fmt.Fprintf(p.Out, "  Archive Size:  %s (uncompressed: %s)\n", formatBytes(summary.FileSizeBytes), formatBytes(summary.UncompressedSizeBytes))
			fmt.Fprintf(p.Out, "  Payload SHA256:%s\n", summary.PayloadSHA256)
			for _, w := range summary.Warnings {
				fmt.Fprintf(p.Out, "  Warning [%s]: %s\n", w.Code, w.Message)
			}
			return nil
		},
	}

	createCmd.Flags().StringVar(&connName, "conn", "", "Saved connection name (required)")
	createCmd.Flags().StringSliceVar(&databases, "db", nil, "Database name(s) to back up (required, repeatable)")
	createCmd.Flags().StringVar(&formatStr, "format", "mvault", "Backup format: mvault, sql.gz, sql")
	createCmd.Flags().StringVar(&outDir, "out", "", "Destination directory (defaults to ~/MySQLVault/backups)")
	createCmd.Flags().StringVar(&fileName, "name", "", "Custom output filename")
	createCmd.Flags().BoolVar(&encrypt, "encrypt", false, "Encrypt .mvault archive with AES-256-GCM")
	createCmd.Flags().StringVar(&passphrase, "passphrase", "", "Encryption passphrase (prefer interactive prompt or MYSQLVAULT_PASSPHRASE)")
	_ = createCmd.MarkFlagRequired("conn")
	_ = createCmd.MarkFlagRequired("db")

	cmd.AddCommand(createCmd)
	return cmd
}