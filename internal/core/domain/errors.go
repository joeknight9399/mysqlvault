package domain

import "errors"

var (
	ErrConnectionFailed         = errors.New("connection failed")
	ErrAuthenticationFailed     = errors.New("authentication failed")
	ErrUnsupportedServerVersion = errors.New("unsupported MySQL server version")
	ErrInsufficientPrivileges   = errors.New("insufficient MySQL privileges")
	ErrDestinationUnavailable   = errors.New("backup destination unavailable")
	ErrInsufficientDiskSpace    = errors.New("insufficient disk space")
	ErrInvalidArchiveFormat     = errors.New("invalid archive format")
	ErrChecksumMismatch         = errors.New("checksum mismatch")
	ErrDecryptionFailed         = errors.New("archive decryption failed")
	ErrTargetDatabaseExists     = errors.New("target database already exists")
	ErrSQLSyntaxExecution       = errors.New("SQL statement execution failed")
)