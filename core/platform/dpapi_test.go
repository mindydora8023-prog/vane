package platform

// The DPAPI round trip.
//
// These tests use the real implementation, because the property being checked is that
// Windows will do this at all: a fake would prove that a map round-trips. Nothing here
// touches a file or the registry - the blob lives in memory for the length of one
// function.
//
// They are skipped on a platform without DPAPI rather than failing: the package builds
// there, and the stub's refusal is what that platform gets.

import (
	"bytes"
	"testing"
)

func TestSecretBoxRoundTrips(t *testing.T) {
	box := DefaultSecretBox()
	if box.Describe() != "dpapi" {
		t.Skipf("DPAPI is not available here (%s)", box.Describe())
	}

	plain := []byte(`{"password":"hunter2","passphrase":"correct horse battery staple"}`)
	cipher, err := box.Protect(plain)
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}

	// The ciphertext must not contain the plaintext: a "protection" that leaked it
	// would pass a round-trip test and no security review.
	if bytes.Contains(cipher, []byte("hunter2")) {
		t.Fatal("the ciphertext contains the plaintext")
	}
	if len(cipher) < len(plain) {
		t.Errorf("ciphertext is shorter than the plaintext (%d < %d), which cannot include a header",
			len(cipher), len(plain))
	}

	back, err := box.Unprotect(cipher)
	if err != nil {
		t.Fatalf("Unprotect: %v", err)
	}
	if !bytes.Equal(back, plain) {
		t.Fatalf("round trip changed the secret:\n got %q\nwant %q", back, plain)
	}

	// A different encryption of the same plaintext must differ, or a stored blob would
	// be a lookup key for anyone who guessed the secret.
	again, err := box.Protect(plain)
	if err != nil {
		t.Fatalf("Protect twice: %v", err)
	}
	if bytes.Equal(cipher, again) {
		t.Error("two protections of the same secret produced the same ciphertext")
	}
}

func TestSecretBoxRefusesATamperedBlob(t *testing.T) {
	box := DefaultSecretBox()
	if box.Describe() != "dpapi" {
		t.Skipf("DPAPI is not available here (%s)", box.Describe())
	}

	cipher, err := box.Protect([]byte("a secret"))
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}

	// DPAPI carries an integrity check, so a flipped bit must be refused rather than
	// decrypted to garbage: garbage would be written back to shared.json.
	tampered := append([]byte(nil), cipher...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := box.Unprotect(tampered); err == nil {
		t.Fatal("a tampered blob was accepted")
	}

	// Truncation is the other way a file is damaged, and it must also be refused.
	if _, err := box.Unprotect(cipher[:len(cipher)/2]); err == nil {
		t.Fatal("a truncated blob was accepted")
	}
}

func TestSecretBoxRefusesEmptyInput(t *testing.T) {
	box := DefaultSecretBox()
	if box.Describe() != "dpapi" {
		t.Skipf("DPAPI is not available here (%s)", box.Describe())
	}

	if _, err := box.Protect(nil); err == nil {
		t.Error("protecting nothing should be refused, not stored as a blob that reads back empty")
	}
	if _, err := box.Unprotect(nil); err == nil {
		t.Error("unprotecting nothing should be refused")
	}
}
