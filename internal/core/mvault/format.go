package mvault

import (
	"time"

	"github.com/mysqlvault/mysqlvault/internal/security/crypto"
)

const (
	FormatVersion    = "1.0"
	PrefixHeaderSize = 16
	FooterTrailerSize = 80
	MaxJSONHeaderSize = 16 * 1024 * 1024 // 16 MiB
	ChunkSizeBytes    = 1024 * 1024      // 1 MiB unencrypted chunk framing

	FlagZstdCompressed uint32 = 1 << 0 // 0x01
	FlagAES256GCM      uint32 = 1 << 1 // 0x02
	FlagMultiDatabase  uint32 = 1 << 2 // 0x04
	FlagKeyfileKDF     uint32 = 1 << 3 // 0x08
)

var (
	PrefixMagic = [8]byte{'M', 'V', 'A', 'U', 'L', 'T', 0x01, 0x00}
	FooterMagic = [8]byte{'M', 'V', 'E', 'N', 'D', 0x01, 0x00, 0x00}
)

type ServerManifest struct {
	Version string `json:"version"`
	Charset string `json:"charset"`
	SQLMode string `json:"sql_mode"`
}

type DatabaseManifest struct {
	Name          string   `json:"name"`
	Tables        []string `json:"tables,omitempty"`
	RoutinesCount int      `json:"routines_count"`
	TriggersCount int      `json:"triggers_count"`
}

type Manifest struct {
	FormatVersion     string                     `json:"format_version"`
	CreatedAtUTC      time.Time                  `json:"created_at_utc"`
	MySQLVaultVersion string                     `json:"mysqlvault_version"`
	SourceServer      ServerManifest             `json:"source_server"`
	Databases         []DatabaseManifest         `json:"databases"`
	Compression       string                     `json:"compression"`
	Encryption        *crypto.EncryptionMetadata `json:"encryption"`
}

type Footer struct {
	UncompressedSHA256 [32]byte
	PayloadSHA256      [32]byte
	UncompressedBytes  uint64
}