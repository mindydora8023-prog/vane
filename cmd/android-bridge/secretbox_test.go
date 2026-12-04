package main

// The Keystore box, exercised without a Keystore.
//
// What is worth testing here is not AES - the Android Keystore does that - but the
// refusals. A box that silently "protects" an empty secret, or reports success when the
// platform answered nothing, would let the sync layer write a credential file that is
// either empty or unreadable, and the user would find out at the next restart.

import (
	"errors"
	"testing"
)

func TestKeystoreBoxRoundTripsThroughTheCallbacks(t *testing.T) {
	var sealed, opened []byte
	box := keystoreSecretBox{
		protect: func(plain []byte) ([]byte, error) {
			sealed = append([]byte("sealed:"), plain...)
			return sealed, nil
		},
		unprotect: func(cipher []byte) ([]byte, error) {
			if string(cipher) != "sealed:hunter2" {
				return nil, errors.New("unexpected blob")
			}
			opened = []byte("hunter2")
			return opened, nil
		},
	}

	if box.Describe() != "android-keystore" {
		t.Errorf("Describe = %q, want android-keystore", box.Describe())
	}

	cipher, err := box.Protect([]byte("hunter2"))
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	if len(cipher) == 0 || cipher[0] == 'h' {
		t.Errorf("the sealed blob looks like plaintext: %q", cipher)
	}

	plain, err := box.Unprotect(cipher)
	if err != nil {
		t.Fatalf("Unprotect: %v", err)
	}
	if string(plain) != "hunter2" {
		t.Errorf("round trip = %q", plain)
	}
}

// TestKeystoreBoxRefusesWithoutCallbacks is the workstation case: a bridge started by a
// test has no Keystore, and storing a credential in the clear must be impossible, not
// merely unlikely.
func TestKeystoreBoxRefusesWithoutCallbacks(t *testing.T) {
	box := keystoreSecretBox{}
	if _, err := box.Protect([]byte("hunter2")); err == nil {
		t.Error("Protect succeeded with no callback")
	}
	if _, err := box.Unprotect([]byte("blob")); err == nil {
		t.Error("Unprotect succeeded with no callback")
	}
}

func TestKeystoreBoxRefusesEmptyInput(t *testing.T) {
	box := keystoreSecretBox{
		protect:   func(plain []byte) ([]byte, error) { return []byte("x"), nil },
		unprotect: func(cipher []byte) ([]byte, error) { return []byte("x"), nil },
	}
	if _, err := box.Protect(nil); err == nil {
		t.Error("an empty secret was sealed")
	}
	if _, err := box.Unprotect(nil); err == nil {
		t.Error("an empty blob was opened")
	}
}

// TestKeystoreBoxRefusesAnEmptyAnswerFromThePlatform covers a Kotlin callback that returned
// null: it arrives as a zero-length slice, and treating that as success would write an
// empty secret file.
func TestKeystoreBoxRefusesAnEmptyAnswerFromThePlatform(t *testing.T) {
	box := keystoreSecretBox{
		protect: func([]byte) ([]byte, error) { return nil, nil },
	}
	if _, err := box.Protect([]byte("hunter2")); err == nil {
		t.Error("an empty ciphertext was accepted as success")
	}
}
