package mvault

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"

	"github.com/klauspost/compress/zstd"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/security/crypto"
)

type HeaderInspection struct {
	Flags      uint32
	Manifest   Manifest
	HeaderHash [32]byte
	Compressed bool
	Encrypted  bool
}

// InspectHeader parses the 16-byte prefix and unencrypted JSON manifest without reading payload frames.
func InspectHeader(r io.Reader) (*HeaderInspection, error) {
	var prefix [PrefixHeaderSize]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return nil, fmt.Errorf("%w: read .mvault prefix: %v", domain.ErrInvalidArchiveFormat, err)
	}
	if !bytes.Equal(prefix[0:8], PrefixMagic[:]) {
		return nil, fmt.Errorf("%w: invalid .mvault magic bytes", domain.ErrInvalidArchiveFormat)
	}

	flags := binary.LittleEndian.Uint32(prefix[8:12])
	headerLen := binary.LittleEndian.Uint32(prefix[12:16])
	if headerLen == 0 || headerLen > MaxJSONHeaderSize {
		return nil, fmt.Errorf("%w: invalid metadata header length %d", domain.ErrInvalidArchiveFormat, headerLen)
	}

	headerBytes := make([]byte, headerLen)
	if _, err := io.ReadFull(r, headerBytes); err != nil {
		return nil, fmt.Errorf("%w: truncated metadata header: %v", domain.ErrInvalidArchiveFormat, err)
	}

	var manifest Manifest
	if err := json.Unmarshal(headerBytes, &manifest); err != nil {
		return nil, fmt.Errorf("%w: corrupt JSON metadata header: %v", domain.ErrInvalidArchiveFormat, err)
	}

	return &HeaderInspection{
		Flags:      flags,
		Manifest:   manifest,
		HeaderHash: sha256.Sum256(headerBytes),
		Compressed: (flags & FlagZstdCompressed) != 0,
		Encrypted:  (flags & FlagAES256GCM) != 0,
	}, nil
}

// StreamReader decrypts, decompresses, and verifies .mvault payload frames and footer integrity on EOF.
type StreamReader struct {
	src         io.Reader
	header      *HeaderInspection
	frameCipher *crypto.FrameCipher
	zstdDec     *zstd.Decoder

	plainBuf         bytes.Reader
	frameSeq         uint64
	uncompressedRead uint64
	uncompressedHash hash.Hash
	payloadHash      hash.Hash
	verifiedFooter   *Footer
	eof              bool
}

func NewStreamReader(src io.Reader, passphrase string) (*StreamReader, error) {
	header, err := InspectHeader(src)
	if err != nil {
		return nil, err
	}

	var fc *crypto.FrameCipher
	if header.Encrypted {
		if passphrase == "" {
			return nil, fmt.Errorf("%w: passphrase required for encrypted .mvault archive", domain.ErrDecryptionFailed)
		}
		if header.Manifest.Encryption == nil {
			return nil, fmt.Errorf("%w: missing encryption metadata in manifest", domain.ErrInvalidArchiveFormat)
		}
		salt, err := base64.StdEncoding.DecodeString(header.Manifest.Encryption.SaltB64)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid base64 salt: %v", domain.ErrInvalidArchiveFormat, err)
		}
		key := crypto.DeriveKey(passphrase, salt, header.Manifest.Encryption.Argon2Params)
		defer crypto.ZeroBytes(key)

		fc, err = crypto.NewFrameCipher(key, header.HeaderHash)
		if err != nil {
			return nil, err
		}
	}

	var zstdDec *zstd.Decoder
	if header.Compressed {
		zstdDec, err = zstd.NewReader(nil)
		if err != nil {
			return nil, fmt.Errorf("init zstd decoder: %w", err)
		}
	}

	return &StreamReader{
		src:              src,
		header:           header,
		frameCipher:      fc,
		zstdDec:          zstdDec,
		uncompressedHash: sha256.New(),
		payloadHash:      sha256.New(),
	}, nil
}

func (r *StreamReader) Manifest() Manifest {
	return r.header.Manifest
}

func (r *StreamReader) VerifiedFooter() *Footer {
	return r.verifiedFooter
}

func (r *StreamReader) Read(p []byte) (int, error) {
	if r.eof {
		return 0, io.EOF
	}
	for r.plainBuf.Len() == 0 {
		if err := r.readNextFrame(); err != nil {
			return 0, err
		}
		if r.eof {
			return 0, io.EOF
		}
	}
	return r.plainBuf.Read(p)
}

func (r *StreamReader) readNextFrame() error {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r.src, lenBuf[:]); err != nil {
		return fmt.Errorf("%w: unexpected EOF reading frame length: %v", domain.ErrInvalidArchiveFormat, err)
	}
	r.payloadHash.Write(lenBuf[:])
	frameLen := binary.LittleEndian.Uint32(lenBuf[:])

	// End-of-Stream sentinel reached; read and verify the 80-byte Integrity Footer Trailer.
	if frameLen == 0 {
		return r.verifyFooter()
	}

	const maxAllowedFrame = ChunkSizeBytes*2 + crypto.NonceSizeBytes + crypto.GCMTagBytes + 65536
	if frameLen > maxAllowedFrame {
		return fmt.Errorf("%w: frame #%d length %d exceeds maximum bound", domain.ErrInvalidArchiveFormat, r.frameSeq, frameLen)
	}

	frameBytes := make([]byte, frameLen)
	if _, err := io.ReadFull(r.src, frameBytes); err != nil {
		return fmt.Errorf("%w: truncated frame #%d: %v", domain.ErrInvalidArchiveFormat, r.frameSeq, err)
	}
	r.payloadHash.Write(frameBytes)

	compressedPayload := frameBytes
	if r.header.Encrypted {
		if len(frameBytes) < crypto.NonceSizeBytes+crypto.GCMTagBytes {
			return fmt.Errorf("%w: encrypted frame #%d too short", domain.ErrDecryptionFailed, r.frameSeq)
		}
		nonce := frameBytes[:crypto.NonceSizeBytes]
		ciphertext := frameBytes[crypto.NonceSizeBytes:]
		var err error
		compressedPayload, err = r.frameCipher.OpenFrame(r.frameSeq, nonce, ciphertext)
		if err != nil {
			return err
		}
	}

	rawSQL := compressedPayload
	if r.header.Compressed {
		var err error
		rawSQL, err = r.zstdDec.DecodeAll(compressedPayload, nil)
		if err != nil {
			return fmt.Errorf("%w: zstd decompression failed on frame #%d: %v", domain.ErrInvalidArchiveFormat, r.frameSeq, err)
		}
	}

	r.uncompressedHash.Write(rawSQL)
	r.uncompressedRead += uint64(len(rawSQL))
	r.frameSeq++
	r.plainBuf.Reset(rawSQL)
	return nil
}

func (r *StreamReader) verifyFooter() error {
	if r.zstdDec != nil {
		r.zstdDec.Close()
		r.zstdDec = nil
	}

	var footerBuf [FooterTrailerSize]byte
	if _, err := io.ReadFull(r.src, footerBuf[:]); err != nil {
		return fmt.Errorf("%w: truncated integrity footer: %v", domain.ErrInvalidArchiveFormat, err)
	}
	if !bytes.Equal(footerBuf[72:80], FooterMagic[:]) {
		return fmt.Errorf("%w: invalid footer magic bytes", domain.ErrInvalidArchiveFormat)
	}

	var f Footer
	copy(f.UncompressedSHA256[:], footerBuf[0:32])
	copy(f.PayloadSHA256[:], footerBuf[32:64])
	f.UncompressedBytes = binary.LittleEndian.Uint64(footerBuf[64:72])

	var actualUncomp, actualPayload [32]byte
	copy(actualUncomp[:], r.uncompressedHash.Sum(nil))
	copy(actualPayload[:], r.payloadHash.Sum(nil))

	if actualPayload != f.PayloadSHA256 {
		return fmt.Errorf("%w: payload SHA-256 mismatch (expected %s, got %s)",
			domain.ErrChecksumMismatch, hex.EncodeToString(f.PayloadSHA256[:]), hex.EncodeToString(actualPayload[:]))
	}
	if actualUncomp != f.UncompressedSHA256 {
		return fmt.Errorf("%w: uncompressed SQL SHA-256 mismatch (expected %s, got %s)",
			domain.ErrChecksumMismatch, hex.EncodeToString(f.UncompressedSHA256[:]), hex.EncodeToString(actualUncomp[:]))
	}
	if r.uncompressedRead != f.UncompressedBytes {
		return fmt.Errorf("%w: uncompressed byte count mismatch (expected %d, got %d)",
			domain.ErrChecksumMismatch, f.UncompressedBytes, r.uncompressedRead)
	}

	r.verifiedFooter = &f
	r.eof = true
	return nil
}