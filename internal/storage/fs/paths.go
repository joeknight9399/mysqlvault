package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

func AppConfigDir() (string, error) {
	if runtime.GOOS == "linux" {
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			dir := filepath.Join(xdg, "mysqlvault")
			return dir, os.MkdirAll(dir, 0o700)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(home, ".config", "mysqlvault")
		return dir, os.MkdirAll(dir, 0o700)
	}

	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	folder := "MySQLVault"
	dir := filepath.Join(base, folder)
	return dir, os.MkdirAll(dir, 0o700)
}

func DefaultBackupDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "MySQLVault", "backups")
	return dir, os.MkdirAll(dir, 0o750)
}

func VerifyDestinationWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrDestinationUnavailable, err)
	}
	probe, err := os.CreateTemp(dir, ".mvault_probe_*")
	if err != nil {
		return fmt.Errorf("%w: directory not writable: %v", domain.ErrDestinationUnavailable, err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}