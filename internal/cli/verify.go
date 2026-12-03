package cli

import (
	"fmt"
	"os"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/verify"
	"github.com/spf13/cobra"
)

func newVerifyCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	var (
		connName, expectedSHA, passphrase string
		testRestore                       bool
	)

	cmd := &cobra.Command{
		Use:   "verify <file>",
		Short: "Verify backup integrity (Tier-1 cryptographic check or Tier-2 sandbox restore)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			filePath := args[0]
			pass := passphrase
			if pass == "" {
				pass = os.Getenv("MYSQLVAULT_PASSPHRASE")
			}

			if pre, err := svc.PreflightRestore(cmd.Context(), "", domain.RestoreRequest{FilePath: filePath}); err == nil && pre.Encrypted && pass == "" {
				pass, err = promptSecret("Archive decryption passphrase: ", p.ErrOut)
				if err != nil {
					return err
				}
			}

			report, err := svc.VerifyBackup(cmd.Context(), connName, verify.VerifyRequest{
				FilePath:       filePath,
				Passphrase:     pass,
				ExpectedSHA256: expectedSHA,
				TestRestore:    testRestore,
			}, nil)
			if err != nil {
				return err
			}

			if p.JSONOut {
				return p.PrintJSON(report)
			}
			fmt.Fprintf(p.Out, "Verification PASSED (%s)\n", report.Tier)
			fmt.Fprintf(p.Out, "  File:               %s\n", report.FilePath)
			fmt.Fprintf(p.Out, "  Format:             %s (encrypted: %v)\n", report.Format, report.Encrypted)
			fmt.Fprintf(p.Out, "  Uncompressed Size:  %s\n", formatBytes(report.UncompressedBytes))
			fmt.Fprintf(p.Out, "  Uncompressed SHA256:%s\n", report.UncompressedSHA256)
			if testRestore {
				fmt.Fprintf(p.Out, "  Sandbox Tables:     %d restored & cleaned up\n", report.RestoredTables)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&testRestore, "test-restore", false, "Run Tier-2 sandbox database restoration test")
	cmd.Flags().StringVar(&connName, "conn", "", "MySQL connection name (required with --test-restore)")
	cmd.Flags().StringVar(&expectedSHA, "sha256", "", "Expected SHA-256 digest")
	cmd.Flags().StringVar(&passphrase, "passphrase", "", "Decryption passphrase for encrypted .mvault archives")

	return cmd
}