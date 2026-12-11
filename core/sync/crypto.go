package sync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	// EnvelopeMagic identifies a Vane 2.0 encrypted sync envelope.
	EnvelopeMagic = "vane-sync-v2"
	// EnvelopeVersion is the current wire format version.
	EnvelopeVersion = 2

	KDFArgon2id      = "argon2id"
	CipherAES256GCM  = "aes-256-gcm"
	envelopeKeyBytes = 32
	envelopeSaltLen  = 16
	envelopeNonceLen = 12

	minKDFTime    = 1
	maxKDFTime    = 32
	minKDFMemory  = 8 * 1024    // 8 MiB
	maxKDFMemory  = 1024 * 1024 // 1 GiB anti-DoS cap
	minKDFThreads = 1
	maxKDFThreads = 16
)

// ErrWrongPassphrase is returned when AES-256-GCM authentication fails due to
// an incorrect passphrase or a modified envelope header/ciphertext.
var ErrWrongPassphrase = errors.New("sync: wrong passphrase or tampered encrypted envelope")

// KDFParams records Argon2id derivation costs inside the outer JSON envelope.
type KDFParams struct {
	Algo    string `json:"algo"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	KeyLen  uint32 `json:"keyLen"`
	Salt    string `json:"salt"`
}

// DefaultKDFParams returns production Argon2id parameters (64 MiB, 3 passes, 4 lanes, 32-byte key).
func DefaultKDFParams() KDFParams {
	return KDFParams{
		Algo:    KDFArgon2id,
		Time:    3,
		Memory:  64 * 1024,
		Threads: 4,
		KeyLen:  envelopeKeyBytes,
	}
}

// Payload is the decrypted inner document containing raw vane.yaml bytes
// (preserving 100% of user comments) and conflict-diagnosis metadata.
type Payload struct {
	YAML        []byte `json:"yaml"`
	DeviceName  string `json:"deviceName"`
	UpdatedAt   int64  `json:"updatedAt"`
	PlainSHA256 string `json:"plainSha256"`
}

// Envelope is the versioned, compact outer JSON object stored on WebDAV.
type Envelope struct {
	Magic      string    `json:"magic"`
	Version    int       `json:"version"`
	Cipher     string    `json:"cipher"`
	KDF        KDFParams `json:"kdf"`
	Nonce      string    `json:"nonce"`
	Ciphertext string    `json:"ciphertext"`
}

// SHA256Hex computes the lowercase hex-encoded SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p KDFParams) validate() ([]byte, error) {
	if p.Algo != KDFArgon2id {
		return nil, fmt.Errorf("sync: unsupported KDF algorithm %q", p.Algo)
	}
	if p.Time < minKDFTime || p.Time > maxKDFTime {
		return nil, fmt.Errorf("sync: KDF time %d out of range [%d, %d]", p.Time, minKDFTime, maxKDFTime)
	}
	if p.Memory < minKDFMemory || p.Memory > maxKDFMemory {
		return nil, fmt.Errorf("sync: KDF memory %d KiB out of range [%d, %d]", p.Memory, minKDFMemory, maxKDFMemory)
	}
	if p.Threads < minKDFThreads || p.Threads > maxKDFThreads {
		return nil, fmt.Errorf("sync: KDF threads %d out of range [%d, %d]", p.Threads, minKDFThreads, maxKDFThreads)
	}
	if p.KeyLen != envelopeKeyBytes {
		return nil, fmt.Errorf("sync: KDF key length %d, want %d", p.KeyLen, envelopeKeyBytes)
	}
	salt, err := base64.StdEncoding.DecodeString(p.Salt)
	if err != nil {
		return nil, fmt.Errorf("sync: invalid base64 KDF salt: %w", err)
	}
	if len(salt) != envelopeSaltLen {
		return nil, fmt.Errorf("sync: KDF salt length %d, want %d", len(salt), envelopeSaltLen)
	}
	return salt, nil
}

func (p KDFParams) aad(version int, cipherName string) []byte {
	return []byte(fmt.Sprintf(
		"%s|%d|%s|%s|%d|%d|%d|%d|%s",
		EnvelopeMagic, version, cipherName, p.Algo, p.Time, p.Memory, p.Threads, p.KeyLen, p.Salt,
	))
}

// SealEnvelope encrypts payload using Argon2id + AES-256-GCM into a compact
// versioned JSON envelope. When kdf is nil, DefaultKDFParams() is used.
func SealEnvelope(payload Payload, passphrase string, kdf *KDFParams) ([]byte, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("sync: passphrase is required")
	}

	params := DefaultKDFParams()
	if kdf != nil {
		params = *kdf
		if params.Algo == "" {
			params.Algo = KDFArgon2id
		}
		if params.KeyLen == 0 {
			params.KeyLen = envelopeKeyBytes
		}
	}
	if params.Salt == "" {
		salt := make([]byte, envelopeSaltLen)
		if _, err := rand.Read(salt); err != nil {
			return nil, fmt.Errorf("sync: generate KDF salt: %w", err)
		}
		params.Salt = base64.StdEncoding.EncodeToString(salt)
	}

	salt, err := params.validate()
	if err != nil {
		return nil, err
	}

	payload.PlainSHA256 = SHA256Hex(payload.YAML)
	if payload.UpdatedAt == 0 {
		payload.UpdatedAt = time.Now().Unix()
	}

	plainBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("sync: marshal payload: %w", err)
	}

	key := argon2.IDKey([]byte(passphrase), salt, params.Time, params.Memory, params.Threads, params.KeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("sync: init AES-256: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("sync: init GCM: %w", err)
	}

	nonce := make([]byte, envelopeNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("sync: generate GCM nonce: %w", err)
	}

	ciphertext := gcm.Seal(nil, nonce, plainBytes, params.aad(EnvelopeVersion, CipherAES256GCM))
	env := Envelope{
		Magic:      EnvelopeMagic,
		Version:    EnvelopeVersion,
		Cipher:     CipherAES256GCM,
		KDF:        params,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	return json.Marshal(env)
}

// OpenEnvelope authenticates and decrypts a compact JSON envelope produced by SealEnvelope.
func OpenEnvelope(data []byte, passphrase string) (Payload, error) {
	var payload Payload
	if strings.TrimSpace(passphrase) == "" {
		return payload, errors.New("sync: passphrase is required")
	}

	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return payload, fmt.Errorf("sync: invalid envelope JSON: %w", err)
	}
	if env.Magic != EnvelopeMagic {
		return payload, fmt.Errorf("sync: unexpected envelope magic %q", env.Magic)
	}
	if env.Version != EnvelopeVersion {
		return payload, fmt.Errorf("sync: unsupported envelope version %d (want %d)", env.Version, EnvelopeVersion)
	}
	if env.Cipher != CipherAES256GCM {
		return payload, fmt.Errorf("sync: unsupported cipher %q", env.Cipher)
	}

	salt, err := env.KDF.validate()
	if err != nil {
		return payload, err
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return payload, fmt.Errorf("sync: invalid base64 nonce: %w", err)
	}
	if len(nonce) != envelopeNonceLen {
		return payload, fmt.Errorf("sync: nonce length %d, want %d", len(nonce), envelopeNonceLen)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return payload, fmt.Errorf("sync: invalid base64 ciphertext: %w", err)
	}

	key := argon2.IDKey([]byte(passphrase), salt, env.KDF.Time, env.KDF.Memory, env.KDF.Threads, env.KDF.KeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return payload, fmt.Errorf("sync: init AES-256: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return payload, fmt.Errorf("sync: init GCM: %w", err)
	}

	plainBytes, err := gcm.Open(nil, nonce, ciphertext, env.KDF.aad(env.Version, env.Cipher))
	if err != nil {
		return payload, ErrWrongPassphrase
	}

	if err := json.Unmarshal(plainBytes, &payload); err != nil {
		return payload, fmt.Errorf("sync: decode decrypted payload: %w", err)
	}
	actualSHA := SHA256Hex(payload.YAML)
	if !strings.EqualFold(actualSHA, payload.PlainSHA256) {
		return payload, errors.New("sync: decrypted payload SHA-256 mismatch")
	}
	payload.PlainSHA256 = actualSHA
	return payload, nil
}
