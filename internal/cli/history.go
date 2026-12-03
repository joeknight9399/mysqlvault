package cli

import (
	"fmt"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/spf13/cobra"
)

func newHistoryCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Inspect local backup operation history",
	}

	var limit int
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List recent backup runs",
		RunE: func(cmd *cobra.Command, args []string) error {
			records, err := svc.ListHistory(cmd.Context(), limit)
			if err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(records)
			}
			if len(records) == 0 {
				fmt.Fprintln(p.Out, "No backup history recorded yet.")
				return nil
			}
			tw := p.NewTabWriter()
			fmt.Fprintln(tw, "ID\tSTARTED (UTC)\tCONNECTION\tDATABASES\tFORMAT\tSIZE\tSTATUS")
			for _, r := range records {
				shortID := r.ID
				if len(shortID) > 8 {
					shortID = shortID[:8]
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					shortID,
					r.StartedAt.Format("2006-01-02 15:04"),
					r.ConnectionName,
					joinOrDash(r.Databases),
					r.Format,
					formatBytes(r.FileSizeBytes),
					r.Status,
				)
			}
			return tw.Flush()
		},
	}
	listCmd.Flags().IntVar(&limit, "limit", 20, "Maximum records to display")

	showCmd := &cobra.Command{
		Use:   "show <backup_id>",
		Short: "Show full metadata and checksums for a backup record",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rec, err := svc.GetHistoryRecord(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(rec)
			}
			fmt.Fprintf(p.Out, "Backup ID:           %s\n", rec.ID)
			fmt.Fprintf(p.Out, "Connection:          %s\n", rec.ConnectionName)
			fmt.Fprintf(p.Out, "Databases:           %s\n", joinOrDash(rec.Databases))
			fmt.Fprintf(p.Out, "Format:              %s (encrypted: %v)\n", rec.Format, rec.Encrypted)
			fmt.Fprintf(p.Out, "Status:              %s\n", rec.Status)
			fmt.Fprintf(p.Out, "File Path:           %s\n", rec.FilePath)
			fmt.Fprintf(p.Out, "Archive Size:        %s (uncompressed: %s)\n", formatBytes(rec.FileSizeBytes), formatBytes(rec.UncompressedSizeBytes))
			fmt.Fprintf(p.Out, "Uncompressed SHA256: %s\n", rec.UncompressedSHA256)
			fmt.Fprintf(p.Out, "Payload SHA256:      %s\n", rec.PayloadSHA256)
			if rec.VerificationStatus != "" {
				fmt.Fprintf(p.Out, "Verification:        %s\n", rec.VerificationStatus)
			}
			if rec.ErrorMessage != "" {
				fmt.Fprintf(p.Out, "Error:               %s\n", rec.ErrorMessage)
			}
			return nil
		},
	}

	cmd.AddCommand(listCmd, showCmd)
	return cmd
}