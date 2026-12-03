package cli

import (
	"fmt"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/spf13/cobra"
)

func newDBCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "db",
		Short: "Discover databases on a MySQL server",
	}

	var connName string
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List accessible databases, table counts, and storage engines",
		RunE: func(cmd *cobra.Command, args []string) error {
			dbs, err := svc.ListDatabases(cmd.Context(), connName)
			if err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(dbs)
			}
			if len(dbs) == 0 {
				fmt.Fprintln(p.Out, "No user databases found.")
				return nil
			}
			tw := p.NewTabWriter()
			fmt.Fprintln(tw, "DATABASE\tTABLES\tEST. SIZE\tENGINES")
			for _, d := range dbs {
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n",
					d.Name, d.TableCount, formatBytes(d.EstimatedBytes), joinOrDash(d.StorageEngines))
			}
			return tw.Flush()
		},
	}
	listCmd.Flags().StringVar(&connName, "conn", "", "Saved connection name (required)")
	_ = listCmd.MarkFlagRequired("conn")

	cmd.AddCommand(listCmd)
	return cmd
}