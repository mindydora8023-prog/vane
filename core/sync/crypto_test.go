package sync

// The envelope, checked against the properties that make it worth having.
//
// These tests do the real Argon2id derivation with a deliberately small cost, because the
// cost is not what is being measured: what matters is that the header travels with the
// file, that a rewritten header fails, and that the wrong passphrase fails rather than
// returning garbage.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
)

// cheapParams is the real format with the smallest costs the reader accepts, so the tests
// do not spend a second of CPU each. The bounds are checked by their own test.
func cheapParams() KDFParams {
	return KDFParams{
		Algo:    KDFArgon2id,
		Time:    minKDFTime,
		Memory:  minKDFMemory,
		Threads: minKDFThreads,
		KeyLen:  keyLenBytes,
	}
}

// sampleShared is a configuration with enough in it that a hash of the zero value would
// not pass by accident.
func sampleShared() config.SharedConfig {
	shared := config.DefaultShared()
	shared.General.SpeedTestConcurrency = 6
	shared.RouteGroups[0].Name = "拦截"
	return shared
}

func TestSealOpenRoundTrip(t *testing.T) {
	shared := sampleShared()
	payload := SnapshotPayload{
		DeviceName: "desktop",
		UpdatedAt:  time.Now().UnixMilli(),
		Shared:     shared,
	}

	body, err := Seal(payload, "correct horse battery staple", cheapParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	// The file is self-describing: a reader needs no out-of-band parameters.
	var envelope Envelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("the file is not JSON: %v", err)
	}
	if envelope.Magic != EnvelopeMagic {
		t.Errorf("magic = %q, want %q", envelope.Magic, EnvelopeMagic)
	}
	if envelope.Version != EnvelopeVersion {
		t.Errorf("version = %d, want %d", envelope.Version, EnvelopeVersion)
	}
	if envelope.KDF.Algo != KDFArgon2id || envelope.KDF.Salt == "" {
		t.Errorf("the KDF parameters did not travel: %+v", envelope.KDF)
	}
	if envelope.Nonce == "" || envelope.Ciphertext == "" {
		t.Errorf("the nonce or ciphertext is missing: %+v", envelope)
	}

	// The plaintext must not be in the file, in any form: a base64-encoded config would
	// pass a round-trip test and leak every rule the user has.
	if bytes.Contains(body, []byte("拦截")) {
		t.Error("the envelope contains the plaintext configuration")
	}
	if bytes.Contains(body, []byte("speedTestConcurrency")) {
		t.Error("the envelope contains a plaintext field name")
	}

	got, err := Open(body, "correct horse battery staple")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got.DeviceName != "desktop" {
		t.Errorf("device = %q, want desktop", got.DeviceName)
	}
	if got.ContentHash == "" {
		t.Error("the payload carries no content hash")
	}
	if got.Shared.General.SpeedTestConcurrency != 6 {
		t.Errorf("the configuration did not survive: %+v", got.Shared.General)
	}
}

func TestOpenRefusesTheWrongPassphrase(t *testing.T) {
	body, err := Seal(SnapshotPayload{Shared: sampleShared()}, "the right one", cheapParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if _, err := Open(body, "the wrong one"); err == nil {
		t.Fatal("the wrong passphrase was accepted")
	} else if !strings.Contains(err.Error(), "passphrase") {
		t.Errorf("the error should name the passphrase: %v", err)
	}
}

func TestOpenRefusesARewrittenHeader(t *testing.T) {
	body, err := Seal(SnapshotPayload{Shared: sampleShared()}, "passphrase", cheapParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	// A cheaper KDF is the attack the AAD exists to stop: an attacker who can rewrite the
	// header could derive a key from a passphrase with one pass and no memory, and the
	// file would open for a brute-force at a fraction of the cost.
	var envelope Envelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	envelope.KDF.Time = 2
	tampered, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, err := Open(tampered, "passphrase"); err == nil {
		t.Fatal("a rewritten KDF cost was accepted; the header is not authenticated")
	}

	// The same for the salt: a different salt derives a different key.
	envelope.KDF.Time = minKDFTime
	envelope.KDF.Salt = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, saltBytes))
	tampered, err = json.Marshal(envelope)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, err := Open(tampered, "passphrase"); err == nil {
		t.Fatal("a rewritten salt was accepted")
	}
}

func TestOpenRefusesATamperedCiphertext(t *testing.T) {
	body, err := Seal(SnapshotPayload{Shared: sampleShared()}, "passphrase", cheapParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	var envelope Envelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	sealed, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil {
		t.Fatalf("decode ciphertext: %v", err)
	}
	sealed[len(sealed)/2] ^= 0xff
	envelope.Ciphertext = base64.StdEncoding.EncodeToString(sealed)
	tampered, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	if _, err := Open(tampered, "passphrase"); err == nil {
		t.Fatal("a flipped ciphertext bit was accepted")
	}
}

func TestOpenRefusesSomethingThatIsNotASnapshot(t *testing.T) {
	cases := map[string][]byte{
		"empty":         nil,
		"not JSON":      []byte("<html>login</html>"),
		"wrong magic":   []byte(`{"magic":"something-else","version":1}`),
		"newer version": []byte(`{"magic":"vane-sync-v1","version":99}`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Open(body, "passphrase"); err == nil {
				t.Fatalf("%s was accepted as a snapshot", name)
			}
		})
	}
}

func TestKDFParamsRefuseDenialOfService(t *testing.T) {
	// A file claiming a terabyte of memory would be an out-of-memory crash rather than a
	// refusal, which is why the bounds exist.
	cases := map[string]KDFParams{
		"too much memory": {Algo: KDFArgon2id, Time: 3, Memory: 4 << 20, Threads: 4, KeyLen: keyLenBytes, Salt: base64.StdEncoding.EncodeToString(make([]byte, saltBytes))},
		"too little time": {Algo: KDFArgon2id, Time: 0, Memory: 64 << 10, Threads: 4, KeyLen: keyLenBytes, Salt: base64.StdEncoding.EncodeToString(make([]byte, saltBytes))},
		"too many cores":  {Algo: KDFArgon2id, Time: 3, Memory: 64 << 10, Threads: 99, KeyLen: keyLenBytes, Salt: base64.StdEncoding.EncodeToString(make([]byte, saltBytes))},
		"wrong key size":  {Algo: KDFArgon2id, Time: 3, Memory: 64 << 10, Threads: 4, KeyLen: 16, Salt: base64.StdEncoding.EncodeToString(make([]byte, saltBytes))},
		"short salt":      {Algo: KDFArgon2id, Time: 3, Memory: 64 << 10, Threads: 4, KeyLen: keyLenBytes, Salt: base64.StdEncoding.EncodeToString([]byte{1, 2, 3})},
		"unknown KDF":     {Algo: "scrypt", Time: 3, Memory: 64 << 10, Threads: 4, KeyLen: keyLenBytes, Salt: base64.StdEncoding.EncodeToString(make([]byte, saltBytes))},
	}
	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			if err := params.validate(); err == nil {
				t.Fatalf("%+v was accepted", params)
			}
		})
	}
}

func TestSealRefusesAnEmptyPassphrase(t *testing.T) {
	// An empty passphrase derives a key anyone can reproduce, which looks protected and
	// is not. Refusing is the only honest answer.
	for _, passphrase := range []string{"", "   ", "\t\n"} {
		if _, err := Seal(SnapshotPayload{Shared: sampleShared()}, passphrase, cheapParams()); err == nil {
			t.Errorf("passphrase %q was accepted", passphrase)
		}
	}
}

func TestSealGeneratesAFreshSaltAndNonce(t *testing.T) {
	first, err := Seal(SnapshotPayload{Shared: sampleShared()}, "passphrase", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	second, err := Seal(SnapshotPayload{Shared: sampleShared()}, "passphrase", DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("two seals of the same configuration produced the same file; the salt or nonce is reused")
	}
}

func TestShortHashKeepsThePrefix(t *testing.T) {
	if got := ShortHash("0123456789abcdef0123"); got != "0123456789ab…" {
		t.Errorf("ShortHash = %q", got)
	}
	if got := ShortHash("short"); got != "short" {
		t.Errorf("ShortHash of a short value = %q", got)
	}
}
