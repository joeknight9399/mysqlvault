package cli

import (
	"fmt"
	"os"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/spf13/cobra"
)

func newConnectCmd(svc *app.VaultService, p *Printer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Manage MySQL server connections",
	}

	var (
		name, host, user, tlsMode, caCert, clientCert, clientKey, defaultDB, password string
		port                                                                        int
		skipTest, noPassword                                                        bool
	)

	addCmd := &cobra.Command{
		Use:   "add",
		Short: "Add and validate a new MySQL connection",
		RunE: func(cmd *cobra.Command, args []string) error {
			pw := password
			if pw == "" {
				pw = os.Getenv("MYSQLVAULT_DB_PASSWORD")
			}
			if pw == "" && !noPassword {
				var err error
				pw, err = promptSecret(fmt.Sprintf("Password for %s@%s: ", user, host), p.ErrOut)
				if err != nil {
					return err
				}
			}

			conn := &domain.Connection{
				Name:           name,
				Host:           host,
				Port:           port,
				Username:       user,
				TLSMode:        domain.TLSMode(tlsMode),
				CACertPath:     caCert,
				ClientCertPath: clientCert,
				ClientKeyPath:  clientKey,
				DefaultDB:      defaultDB,
			}

			report, err := svc.AddConnection(cmd.Context(), conn, pw, skipTest)
			if err != nil {
				return err
			}

			if p.JSONOut {
				return p.PrintJSON(map[string]any{"connection": conn, "compatibility": report})
			}
			fmt.Fprintf(p.Out, "Saved connection %q (%s@%s:%d)\n", conn.Name, conn.Username, conn.Host, conn.Port)
			if report != nil {
				fmt.Fprintf(p.Out, "Server Version: %s (Supported: %v)\n", report.RawVersion, report.Supported)
				for _, w := range report.Warnings {
					fmt.Fprintf(p.Out, "Warning [%s]: %s\n", w.Code, w.Message)
				}
			}
			return nil
		},
	}
	addCmd.Flags().StringVar(&name, "name", "", "Unique connection profile name (required)")
	addCmd.Flags().StringVar(&host, "host", "127.0.0.1", "MySQL server host")
	addCmd.Flags().IntVar(&port, "port", 3306, "MySQL server port")
	addCmd.Flags().StringVar(&user, "user", "", "MySQL username (required)")
	addCmd.Flags().StringVar(&password, "password", "", "MySQL password (prefer interactive prompt or MYSQLVAULT_DB_PASSWORD)")
	addCmd.Flags().BoolVar(&noPassword, "no-password", false, "Connect without a password")
	addCmd.Flags().StringVar(&tlsMode, "tls", "false", "TLS mode: false, true, skip-verify, custom")
	addCmd.Flags().StringVar(&caCert, "ca-cert", "", "Path to CA PEM certificate (for --tls custom)")
	addCmd.Flags().StringVar(&clientCert, "client-cert", "", "Path to client PEM certificate")
	addCmd.Flags().StringVar(&clientKey, "client-key", "", "Path to client PEM private key")
	addCmd.Flags().StringVar(&defaultDB, "db", "", "Optional default database")
	addCmd.Flags().BoolVar(&skipTest, "skip-test", false, "Save without testing server connectivity")
	_ = addCmd.MarkFlagRequired("name")
	_ = addCmd.MarkFlagRequired("user")

	testCmd := &cobra.Command{
		Use:   "test <name>",
		Short: "Test connectivity and inspect MySQL server compatibility",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, report, err := svc.TestConnection(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(map[string]any{"connection": conn, "compatibility": report})
			}
			fmt.Fprintf(p.Out, "Connection %q OK — MySQL %s (charset: %s, supported: %v)\n",
				conn.Name, report.RawVersion, report.ServerCharset, report.Supported)
			for _, w := range report.Warnings {
				fmt.Fprintf(p.Out, "Warning [%s]: %s\n", w.Code, w.Message)
			}
			return nil
		},
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List saved MySQL connections",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := svc.ListConnections(cmd.Context())
			if err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(list)
			}
			if len(list) == 0 {
				fmt.Fprintln(p.Out, "No saved connections.")
				return nil
			}
			tw := p.NewTabWriter()
			fmt.Fprintln(tw, "NAME\tHOST\tUSER\tTLS\tVERSION")
			for _, c := range list {
				ver := c.LastMySQLVersion
				if ver == "" {
					ver = "-"
				}
				fmt.Fprintf(tw, "%s\t%s:%d\t%s\t%s\t%s\n", c.Name, c.Host, c.Port, c.Username, c.TLSMode, ver)
			}
			return tw.Flush()
		},
	}

	removeCmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Delete a saved connection and remove its keyring secret",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.RemoveConnection(cmd.Context(), args[0]); err != nil {
				return err
			}
			if p.JSONOut {
				return p.PrintJSON(map[string]any{"removed": args[0]})
			}
			fmt.Fprintf(p.Out, "Removed connection %q\n", args[0])
			return nil
		},
	}

	cmd.AddCommand(addCmd, testCmd, listCmd, removeCmd)
	return cmd
}