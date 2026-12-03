package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/cli"
	"github.com/mysqlvault/mysqlvault/internal/security/keyring"
	"github.com/mysqlvault/mysqlvault/internal/security/redact"
	"github.com/mysqlvault/mysqlvault/internal/storage/fs"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	jsonFlag := hasJSONFlag(os.Args[1:])
	printer := &cli.Printer{Out: os.Stdout, ErrOut: os.Stderr, JSONOut: jsonFlag}

	baseHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})
	logger := slog.New(redact.NewHandler(baseHandler))

	cfgDir, err := fs.AppConfigDir()
	if err != nil {
		printer.PrintError(err)
		os.Exit(cli.ExitGeneralError)
	}

	stateDB, err := sqlite.Open(filepath.Join(cfgDir, "state.db"))
	if err != nil {
		printer.PrintError(err)
		os.Exit(cli.ExitGeneralError)
	}
	defer stateDB.Close()

	svc := app.NewVaultService(stateDB, keyring.NewOSKeyringStore(), logger)
	rootCmd := cli.NewRootCommand(svc, os.Stdout, os.Stderr)

	if err := rootCmd.ExecuteContext(ctx); err != nil {
		printer.PrintError(err)
		os.Exit(cli.MapExitCode(err))
	}
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--json" {
			return true
		}
	}
	return false
}