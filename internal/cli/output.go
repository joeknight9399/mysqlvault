package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"golang.org/x/term"
)

const (
	ExitSuccess      = 0
	ExitGeneralError = 1
	ExitConnError    = 2
	ExitVerifyError  = 3
	ExitCancelled    = 4
)

type CLIError struct {
	Code int
	Err  error
}

func (e *CLIError) Error() string { return e.Err.Error() }
func (e *CLIError) Unwrap() error { return e.Err }

func MapExitCode(err error) int {
	if err == nil {
		return ExitSuccess
	}
	var cliErr *CLIError
	if errors.As(err, &cliErr) {
		return cliErr.Code
	}
	if errors.Is(err, context.Canceled) {
		return ExitCancelled
	}
	if errors.Is(err, domain.ErrConnectionFailed) ||
		errors.Is(err, domain.ErrAuthenticationFailed) ||
		errors.Is(err, domain.ErrUnsupportedServerVersion) ||
		errors.Is(err, domain.ErrInsufficientPrivileges) {
		return ExitConnError
	}
	if errors.Is(err, domain.ErrInvalidArchiveFormat) ||
		errors.Is(err, domain.ErrChecksumMismatch) ||
		errors.Is(err, domain.ErrDecryptionFailed) {
		return ExitVerifyError
	}
	return ExitGeneralError
}

type Printer struct {
	Out     io.Writer
	ErrOut  io.Writer
	JSONOut bool
}

func (p *Printer) PrintJSON(v any) error {
	enc := json.NewEncoder(p.Out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (p *Printer) PrintError(err error) {
	if p.JSONOut {
		_ = json.NewEncoder(p.ErrOut).Encode(map[string]any{
			"error":     err.Error(),
			"exit_code": MapExitCode(err),
		})
		return
	}
	fmt.Fprintf(p.ErrOut, "Error: %v\n", err)
}

func (p *Printer) NewTabWriter() *tabwriter.Writer {
	return tabwriter.NewWriter(p.Out, 0, 4, 2, ' ', 0)
}

func promptSecret(prompt string, out io.Writer) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("stdin is not a terminal; supply secret via flag or environment variable")
	}
	fmt.Fprint(out, prompt)
	raw, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func joinOrDash(items []string) string {
	if len(items) == 0 {
		return "-"
	}
	return strings.Join(items, ", ")
}