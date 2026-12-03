package mvault

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/security/crypto"
)

type WriterOptions struct {
	Manifest   Manifest
	Compress   bool
	Passphrase string
}

type WriteResult struct {
	UncompressedBytes  int64
	TotalArchiveBytes  int64
	UncompressedSHA256 string
	PayloadSHA256      string
	Encrypted          bool
}

// StreamWriter accepts raw uncompressed SQL bytes via Write(), buffers into 1 MiB chunks,
// compresses with Zstd, optionally encrypts with AES-256-GCM, and writes the 80-byte footer on Close().
type StreamWriter struct {
	dst         io.Writer
	compress    bool
	encrypted   bool
	zstdEnc     *zstd.Encoder
	frameCipher *crypto.FrameCipher

	chunkBuf         bytes.Buffer
	frameSeq         uint64
	uncompressedSize uint64
	totalWritten     int64

	uncompressedHash hash.Hash
	payloadHash      hash.Hash
	closed           bool
}

func NewStreamWriter(dst io.Writer, opts WriterOptions) (*StreamWriter, error) {
	manifest := opts.Manifest
	if manifest.FormatVersion == "" {
		manifest.FormatVersion = FormatVersion
	}
	if manifest.CreatedAtUTC.IsZero() {
		manifest.CreatedAtUTC = time.Now().UTC()
	}
	if manifest.MySQLVaultVersion == "" {
		manifest.MySQLVaultVersion = "0.1.0"
	}

	var flags uint32
	if opts.Compress {
		flags |= FlagZstdCompressed
		manifest.Compression = "zstd"
	} else {
		manifest.Compression = "none"
	}
	if len(manifest.Databases) > 1 {
		flags |= FlagMultiDatabase
	}

	var encMeta *crypto.EncryptionMetadata
	var salt []byte
	if opts.Passphrase != "" {
		flags |= FlagAES256GCM
		var err error
		encMeta, salt, err = crypto.NewEncryptionMetadata()
		if err != nil {
			return nil, err
		}
		manifest.Encryption = encMeta
	}

	headerJSON, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("marshal .mvault manifest: %w", err)
	}
	if len(headerJSON) > MaxJSONHeaderSize {
		return nil, fmt.Errorf("%w: JSON header exceeds %d bytes", domain.ErrInvalidArchiveFormat, MaxJSONHeaderSize)
	}

	headerHash := sha256.Sum256(headerJSON)

	var fc *crypto.FrameCipher
	if opts.Passphrase != "" {
		key := crypto.DeriveKey(opts.Passphrase, salt, encMeta.Argon2Params)
		defer crypto.ZeroBytes(key)

		fc, err = crypto.NewFrameCipher(key, headerHash)
		if err != nil {
			return nil, err
		}
	}

	var zstdEnc *zstd.Encoder
	if opts.Compress {
		zstdEnc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
		if err != nil {
			return nil, fmt.Errorf("init zstd encoder: %w", err)
		}
	}

	// Write 16-byte Prefix Header
	var prefix [PrefixHeaderSize]byte
	copy(prefix[0:8], PrefixMagic[:])
	binary.LittleEndian.PutUint32(prefix[8:12], flags)
	binary.LittleEndian.PutUint32(prefix[12:16], uint32(len(headerJSON)))

	if _, err := dst.Write(prefix[:]); err != nil {
		if zstdEnc != nil {
			_ = zstdEnc.Close()
		}
		return nil, fmt.Errorf("write prefix header: %w", err)
	}
	if _, err := dst.Write(headerJSON); err != nil {
		if zstdEnc != nil {
			_ = zstdEnc.Close()
		}
		return nil, fmt.Errorf("write metadata header: %w", err)
	}

	return &StreamWriter{
		dst:              dst,
		compress:         opts.Compress,
		encrypted:        opts.Passphrase != "",
		zstdEnc:          zstdEnc,
		frameCipher:      fc,
		totalWritten:     int64(PrefixHeaderSize + len(headerJSON)),
		uncompressedHash: sha256.New(),
		payloadHash:      sha256.New(),
	}, nil
}

func (w *StreamWriter) Write(p []byte) (int, error) {
	if w.closed {
		return 0, io.ErrClosedPipe
	}
	total := len(p)
	for len(p) > 0 {
		space := ChunkSizeBytes - w.chunkBuf.Len()
		take := len(p)
		if take > space {
			take = space
		}
		w.chunkBuf.Write(p[:take])
		w.uncompressedHash.Write(p[:take])
		w.uncompressedSize += uint64(take)
		p = p[take:]

		if w.chunkBuf.Len() == ChunkSizeBytes {
			if err := w.flushChunk(); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

func (w *StreamWriter) flushChunk() error {
	if w.chunkBuf.Len() == 0 {
		return nil
	}

	raw := w.chunkBuf.Bytes()
	payload := raw
	if w.compress {
		payload = w.zstdEnc.EncodeAll(raw, make([]byte, 0, len(raw)/2))
	}

	var nonce, frameBody []byte
	if w.encrypted {
		var err error
		nonce, frameBody, err = w.frameCipher.SealFrame(w.frameSeq, payload)
		if err != nil {
			return err
		}
	} else {
		frameBody = payload
	}

	frameLen := uint32(len(nonce) + len(frameBody))
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], frameLen)

	if err := w.writePayloadBytes(lenBuf[:]); err != nil {
		return err
	}
	if len(nonce) > 0 {
		if err := w.writePayloadBytes(nonce); err != nil {
			return err
		}
	}
	if err := w.writePayloadBytes(frameBody); err != nil {
		return err
	}

	w.chunkBuf.Reset()
	w.frameSeq++
	return nil
}

func (w *StreamWriter) writePayloadBytes(b []byte) error {
	n, err := w.dst.Write(b)
	w.totalWritten += int64(n)
	if n > 0 {
		w.payloadHash.Write(b[:n])
	}
	return err
}

func (w *StreamWriter) Close() (*WriteResult, error) {
	if w.closed {
		return nil, io.ErrClosedPipe
	}
	if err := w.flushChunk(); err != nil {
		return nil, err
	}
	if w.zstdEnc != nil {
		_ = w.zstdEnc.Close()
	}

	// Write End-of-Stream sentinel frame length (0x00000000)
	var eos [4]byte
	if err := w.writePayloadBytes(eos[:]); err != nil {
		return nil, fmt.Errorf("write EOS marker: %w", err)
	}

	var uncompSum, payloadSum [32]byte
	copy(uncompSum[:], w.uncompressedHash.Sum(nil))
	copy(payloadSum[:], w.payloadHash.Sum(nil))

	// Write 80-byte Integrity Footer Trailer
	var footer [FooterTrailerSize]byte
	copy(footer[0:32], uncompSum[:])
	copy(footer[32:64], payloadSum[:])
	binary.LittleEndian.PutUint64(footer[64:72], w.uncompressedSize)
	copy(footer[72:80], FooterMagic[:])

	n, err := w.dst.Write(footer[:])
	w.totalWritten += int64(n)
	if err != nil {
		return nil, fmt.Errorf("write integrity footer: %w", err)
	}

	w.closed = true
	return &WriteResult{
		UncompressedBytes:  int64(w.uncompressedSize),
		TotalArchiveBytes:  w.totalWritten,
		UncompressedSHA256: hex.EncodeToString(uncompSum[:]),
		PayloadSHA256:      hex.EncodeToString(payloadSum[:]),
		Encrypted:          w.encrypted,
	}, nil
}