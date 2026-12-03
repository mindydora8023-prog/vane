// Package sync keeps shared.json encrypted on a WebDAV server.
//
// The design is one sentence: the remote holds an opaque encrypted file, and the only
// thing that may leave this machine in the clear is the user's passphrase, typed once.
//
// Three properties follow from that, and they are the reason for the shapes below:
//
//	The header is self-contained. The KDF parameters, the salt and the nonce travel
//	inside the file, so a future Android client can open a snapshot written by a
//	Windows one without a version-negotiation protocol. The header is bound to the
//	ciphertext as AES-GCM's additional data, so a rewritten parameter fails the tag
//	rather than silently weakening the key.
//
//	Credentials never reach shared.json. The WebDAV password and the snapshot
//	passphrase are stored under DPAPI, in a file of their own. shared.json syncs; a
//	secret in it would sync too.
//
//	The conflict is three-way. local, base and remote are compared, so "both sides
//	changed" is distinguishable from "one side changed", and a conflict is never
//	resolved by overwriting the other device.
package sync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/vane-proxy/vane/core/config"
)

// EnvelopeMagic marks a file as a Vane snapshot. A file that does not start with it is
// refused before any decryption is attempted, so pointing the client at the wrong remote
// path produces a clear error rather than a MAC failure.
const EnvelopeMagic = "vane-sync-v1"

// EnvelopeVersion is the format version. A reader refuses a newer major version rather
// than guessing at its fields.
const EnvelopeVersion = 1

// KDF algorithm names. Only argon2id is written; the name is checked so a future
// algorithm can be added without changing the version.
const (
	KDFArgon2id  = "argon2id"
	CipherAESGCM = "aes-256-gcm"
)

// KDFParams are the Argon2id costs, recorded in the envelope.
//
// They travel with the file because they are part of the key: a reader that assumed
// different ones would derive a different key and report a wrong passphrase. The bounds
// in validate are a denial-of-service guard - a hostile file claiming 64 GiB of memory
// would otherwise be an out-of-memory crash rather than a refusal.
type KDFParams struct {
	Algo    string `json:"algo"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	KeyLen  uint32 `json:"keyLen"`
	Salt    string `json:"salt"`
}

// Bounds on the KDF costs a reader will accept. The lower bound is what makes a
// passphrase worth anything; the upper bound is what keeps a malicious file from
// exhausting memory.
const (
	minKDFTime    = 1
	maxKDFTime    = 32
	minKDFMemory  = 8 * 1024 // 8 MiB
	maxKDFMemory  = 1024 * 1024
	minKDFThreads = 1
	maxKDFThreads = 16
	keyLenBytes   = 32
	saltBytes     = 16
	nonceBytes    = 12
)

// DefaultKDFParams are the costs a new snapshot is written with.
//
// 64 MiB and three passes: roughly a tenth of a second on a desktop, and expensive
// enough that guessing a passphrase from a stolen file is not the cheap path.
func DefaultKDFParams() KDFParams {
	return KDFParams{
		Algo:    KDFArgon2id,
		Time:    3,
		Memory:  64 * 1024,
		Threads: 4,
		KeyLen:  keyLenBytes,
	}
}

// Envelope is the file on the server. Every field is needed to open it, which is what
// makes the format portable.
type Envelope struct {
	Magic   string    `json:"magic"`
	Version int       `json:"version"`
	KDF     KDFParams `json:"kdf"`
	// Nonce is the AES-GCM nonce, base64. A nonce reused with the same key breaks GCM
	// completely, which is why it is generated fresh for every write.
	Nonce string `json:"nonce"`
	// Ciphertext is base64, and includes GCM's authentication tag.
	Ciphertext string `json:"ciphertext"`
}

// SnapshotPayload is what the envelope carries: the synced settings and enough metadata
// for a conflict to be explained to a person.
type SnapshotPayload struct {
	SchemaVersion int    `json:"schemaVersion"`
	DeviceName    string `json:"deviceName"`
	// UpdatedAt is Unix milliseconds on the writing device.
	UpdatedAt int64 `json:"updatedAt"`
	// ContentHash is the shared config's canonical hash, so a reader can tell that the
	// bytes it decrypted describe the config it expected.
	ContentHash string `json:"contentHash"`
	//  Shared is the configuration itself.
	Shared config.SharedConfig `json:"shared"`
}

// aad builds the additional data the header is bound to.
//
// Every field that changes the key or the plaintext is in it, so a rewritten header
// produces a tag mismatch instead of a different key. The nonce is deliberately absent:
// it is authenticated as part of the GCM nonce, not as data.
func (p KDFParams) aad(version int) []byte {
	return []byte(fmt.Sprintf("%s|%d|%s|%d|%d|%d|%d|%s",
		EnvelopeMagic, version, p.Algo, p.Time, p.Memory, p.Threads, p.KeyLen, p.Salt))
}

// validate checks a header before it is used to derive a key.
func (p KDFParams) validate() error {
	if p.Algo != KDFArgon2id {
		return fmt.Errorf("sync: unsupported KDF %q", p.Algo)
	}
	if p.Time < minKDFTime || p.Time > maxKDFTime {
		return fmt.Errorf("sync: KDF time %d is outside %d..%d", p.Time, minKDFTime, maxKDFTime)
	}
	if p.Memory < minKDFMemory || p.Memory > maxKDFMemory {
		return fmt.Errorf("sync: KDF memory %d KiB is outside %d..%d", p.Memory, minKDFMemory, maxKDFMemory)
	}
	if p.Threads < minKDFThreads || p.Threads > maxKDFThreads {
		return fmt.Errorf("sync: KDF threads %d is outside %d..%d", p.Threads, minKDFThreads, maxKDFThreads)
	}
	// A short key is not a weaker passphrase, it is a broken cipher: AES-256-GCM has
	// one key size.
	if p.KeyLen != keyLenBytes {
		return fmt.Errorf("sync: KDF key length %d, want %d", p.KeyLen, keyLenBytes)
	}
	salt, err := base64.StdEncoding.DecodeString(p.Salt)
	if err != nil {
		return fmt.Errorf("sync: the salt is not base64: %w", err)
	}
	if len(salt) != saltBytes {
		return fmt.Errorf("sync: the salt is %d bytes, want %d", len(salt), saltBytes)
	}
	return nil
}

// deriveKey runs Argon2id with the header's parameters.
func (p KDFParams) deriveKey(passphrase []byte) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(p.Salt)
	if err != nil {
		return nil, fmt.Errorf("sync: the salt is not base64: %w", err)
	}
	return argon2.IDKey(passphrase, salt, p.Time, p.Memory, p.Threads, p.KeyLen), nil
}

// ErrWrongPassphrase is returned when the tag does not verify.
//
// It is its own error because it is the one failure a user can act on, and because
// "wrong passphrase" and "corrupt file" are the same event to GCM: a single bit of either
// produces the same tag mismatch, so the message names both.
var ErrWrongPassphrase = errors.New("sync: wrong passphrase, or the file was modified")

// Seal encrypts payload with passphrase and returns the file's bytes.
func Seal(payload SnapshotPayload, passphrase string, params KDFParams) ([]byte, error) {
	if strings.TrimSpace(passphrase) == "" {
		// An empty passphrase would encrypt with a key anyone can derive, which is
		// worse than refusing: it looks protected.
		return nil, errors.New("sync: a passphrase is required")
	}
	if params.Algo == "" {
		params = DefaultKDFParams()
	}
	if params.Salt == "" {
		salt := make([]byte, saltBytes)
		if _, err := rand.Read(salt); err != nil {
			return nil, fmt.Errorf("sync: generate a salt: %w", err)
		}
		params.Salt = base64.StdEncoding.EncodeToString(salt)
	}
	if err := params.validate(); err != nil {
		return nil, err
	}

	// The hash is recomputed rather than trusted: a payload assembled by a caller that
	// forgot to set it would produce a file every reader rejects.
	hash, err := payload.Shared.CanonicalHash()
	if err != nil {
		return nil, fmt.Errorf("sync: hash the configuration: %w", err)
	}
	payload.ContentHash = hash
	if payload.SchemaVersion == 0 {
		payload.SchemaVersion = config.SchemaVersion
	}

	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("sync: encode the snapshot: %w", err)
	}

	key, err := params.deriveKey([]byte(passphrase))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("sync: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("sync: new GCM: %w", err)
	}

	nonce := make([]byte, nonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("sync: generate a nonce: %w", err)
	}

	// The header's fields are the additional data, so a rewritten KDF cost or salt
	// fails the tag rather than producing a different key that "decrypts" to garbage.
	sealed := gcm.Seal(nil, nonce, plain, params.aad(EnvelopeVersion))

	envelope := Envelope{
		Magic:      EnvelopeMagic,
		Version:    EnvelopeVersion,
		KDF:        params,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	}
	body, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("sync: encode the envelope: %w", err)
	}
	return append(body, '\n'), nil
}

// Open decrypts a snapshot and returns its payload.
func Open(data []byte, passphrase string) (SnapshotPayload, error) {
	var payload SnapshotPayload
	if strings.TrimSpace(passphrase) == "" {
		return payload, errors.New("sync: a passphrase is required")
	}

	var envelope Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return payload, fmt.Errorf("sync: the remote file is not a Vane snapshot: %w", err)
	}
	if envelope.Magic != EnvelopeMagic {
		return payload, fmt.Errorf("sync: the remote file is not a Vane snapshot (magic %q)", envelope.Magic)
	}
	if envelope.Version != EnvelopeVersion {
		return payload, fmt.Errorf("sync: snapshot version %d, this build reads %d", envelope.Version, EnvelopeVersion)
	}
	if err := envelope.KDF.validate(); err != nil {
		return payload, err
	}

	nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
	if err != nil {
		return payload, fmt.Errorf("sync: the nonce is not base64: %w", err)
	}
	if len(nonce) != nonceBytes {
		return payload, fmt.Errorf("sync: the nonce is %d bytes, want %d", len(nonce), nonceBytes)
	}
	sealed, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil {
		return payload, fmt.Errorf("sync: the ciphertext is not base64: %w", err)
	}

	key, err := envelope.KDF.deriveKey([]byte(passphrase))
	if err != nil {
		return payload, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return payload, fmt.Errorf("sync: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return payload, fmt.Errorf("sync: new GCM: %w", err)
	}

	plain, err := gcm.Open(nil, nonce, sealed, envelope.KDF.aad(envelope.Version))
	if err != nil {
		return payload, ErrWrongPassphrase
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		return payload, fmt.Errorf("sync: decode the snapshot: %w", err)
	}

	// The hash is checked against the config that was decrypted: a payload edited
	// through the envelope (rather than by someone holding the passphrase) would
	// otherwise be applied and then re-published with its own hash.
	hash, err := payload.Shared.CanonicalHash()
	if err != nil {
		return payload, fmt.Errorf("sync: hash the configuration: %w", err)
	}
	if !strings.EqualFold(hash, payload.ContentHash) {
		return payload, fmt.Errorf("sync: the snapshot's content hash does not match its configuration")
	}
	return payload, nil
}

// ShortHash keeps a hash readable in a UI and in a log line.
func ShortHash(hash string) string {
	hash = strings.TrimSpace(hash)
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12] + "…"
}

// HashOf is the canonical hash of a configuration, for callers that do not have one.
func HashOf(shared config.SharedConfig) (string, error) {
	return shared.CanonicalHash()
}

// ZeroHash is the hash of "no configuration", used as an absent base.
const ZeroHash = ""
