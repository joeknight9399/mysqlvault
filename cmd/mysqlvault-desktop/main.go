package main

import (
	_ "embed"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/mysqlvault/mysqlvault/frontend"
	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/gui"
	"github.com/mysqlvault/mysqlvault/internal/security/keyring"
	"github.com/mysqlvault/mysqlvault/internal/security/redact"
	"github.com/mysqlvault/mysqlvault/internal/storage/fs"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

//go:embed appicon.png
var appIcon []byte

func main() {
	baseHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(redact.NewHandler(baseHandler))

	cfgDir, err := fs.AppConfigDir()
	if err != nil {
		logger.Error("resolve app config dir", "err", err)
		os.Exit(1)
	}

	stateDB, err := sqlite.Open(filepath.Join(cfgDir, "state.db"))
	if err != nil {
		logger.Error("open sqlite state db", "err", err)
		os.Exit(1)
	}
	defer stateDB.Close()

	svc := app.NewVaultService(stateDB, keyring.NewOSKeyringStore(), logger)
	bridge := gui.NewDesktopBridge(svc)

	err = wails.Run(&options.App{
		Title:     "MySQLVault",
		Width:     1200,
		Height:    780,
		MinWidth:  960,
		MinHeight: 640,
		AssetServer: &assetserver.Options{
			Assets: frontend.Assets,
		},
		BackgroundColour: &options.RGBA{R: 11, G: 12, B: 14, A: 1},
		OnStartup:        bridge.Startup,
		Bind: []any{
			bridge,
		},
		Linux: &linux.Options{
			Icon:        appIcon,
			ProgramName: "MySQLVault",
		},
	})
	if err != nil {
		logger.Error("wails runtime error", "err", err)
		os.Exit(1)
	}
}