package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"golang.org/x/crypto/argon2"
)

const (
	SaltSizeBytes  = 16
	KeySizeBytes   = 32
	NonceSizeBytes = 12
	GCMTagBytes    = 16

	DefaultArgonTime        uint32 = 3
	DefaultArgonMemoryKiB   uint32 = 65536 // 64 MiB
	DefaultArgonParallelism uint8  = 4
)

type Argon2Params struct {
	Time        uint32 `json:"time"`
	MemoryKiB   uint32 `json:"memory_kib"`
	Parallelism uint8  `json:"parallelism"`
}

type EncryptionMetadata struct {
	Cipher       string       `json:"cipher"`
	KDF          string       `json:"kdf"`
	SaltB64      string       `json:"salt_b64"`
	Argon2Params Argon2Params `json:"argon2_params"`
}

func NewEncryptionMetadata() (*EncryptionMetadata, []byte, error) {
	salt := make([]byte, SaltSizeBytes)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, nil, fmt.Errorf("generate cryptographic salt: %w", err)
	}
	meta := &EncryptionMetadata{
		Cipher:  "AES-256-GCM",
		KDF:     "Argon2id",
		SaltB64: base64.StdEncoding.EncodeToString(salt),
		Argon2Params: Argon2Params{
			Time:        DefaultArgonTime,
			MemoryKiB:   DefaultArgonMemoryKiB,
			Parallelism: DefaultArgonParallelism,
		},
	}
	return meta, salt, nil
}

func DeriveKey(passphrase string, salt []byte, params Argon2Params) []byte {
	if params.Time == 0 {
		params.Time = DefaultArgonTime
	}
	if params.MemoryKiB == 0 {
		params.MemoryKiB = DefaultArgonMemoryKiB
	}
	if params.Parallelism == 0 {
		params.Parallelism = DefaultArgonParallelism
	}
	return argon2.IDKey([]byte(passphrase), salt, params.Time, params.MemoryKiB, params.Parallelism, KeySizeBytes)
}

func ZeroBytes(b []byte) {
	clear(b)
}

type FrameCipher struct {
	aead       cipher.AEAD
	headerHash [32]byte
}

func NewFrameCipher(key []byte, headerSHA256 [32]byte) (*FrameCipher, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init GCM mode: %w", err)
	}
	return &FrameCipher{
		aead:       aead,
		headerHash: headerSHA256,
	}, nil
}

func (fc *FrameCipher) buildAAD(frameSeq uint64) []byte {
	aad := make([]byte, 8+32)
	binary.LittleEndian.PutUint64(aad[:8], frameSeq)
	copy(aad[8:], fc.headerHash[:])
	return aad
}

// SealFrame encrypts a payload chunk and returns (nonce, ciphertextWithTag).
func (fc *FrameCipher) SealFrame(frameSeq uint64, plaintext []byte) ([]byte, []byte, error) {
	nonce := make([]byte, NonceSizeBytes)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("generate frame nonce: %w", err)
	}
	aad := fc.buildAAD(frameSeq)
	ciphertext := fc.aead.Seal(nil, nonce, plaintext, aad)
	return nonce, ciphertext, nil
}

// OpenFrame decrypts and authenticates a payload chunk against its sequence index and header digest.
func (fc *FrameCipher) OpenFrame(frameSeq uint64, nonce, ciphertext []byte) ([]byte, error) {
	if len(nonce) != NonceSizeBytes {
		return nil, fmt.Errorf("%w: invalid frame nonce length %d", domain.ErrDecryptionFailed, len(nonce))
	}
	aad := fc.buildAAD(frameSeq)
	plaintext, err := fc.aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("%w: frame #%d authentication failed: %v", domain.ErrDecryptionFailed, frameSeq, err)
	}
	return plaintext, nil
}