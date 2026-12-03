package cli

import (
	"io"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/spf13/cobra"
)

type RootOptions struct {
	JSONOut bool
}

func NewRootCommand(svc *app.VaultService, out, errOut io.Writer) *cobra.Command {
	opts := &RootOptions{}
	printer := &Printer{Out: out, ErrOut: errOut}

	rootCmd := &cobra.Command{
		Use:           "mysqlvault",
		Short:         "Reliable, portable MySQL backup and recovery utility",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			printer.JSONOut = opts.JSONOut
		},
	}

	rootCmd.PersistentFlags().BoolVar(&opts.JSONOut, "json", false, "Output structured JSON for automation")

	rootCmd.AddCommand(
		newConnectCmd(svc, printer),
		newDBCmd(svc, printer),
		newBackupCmd(svc, printer),
		newRestoreCmd(svc, printer),
		newVerifyCmd(svc, printer),
		newHistoryCmd(svc, printer),
		newScheduleCmd(svc, printer),
		newDaemonCmd(svc, printer),
	)

	return rootCmd
}