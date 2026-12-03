package runtimeinfo

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteReadRemove(t *testing.T) {
	dir := t.TempDir()

	if _, err := Read(dir); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Read with no file: want ErrNotFound, got %v", err)
	}

	want := Info{
		PID:                os.Getpid(),
		APIEndpoint:        "127.0.0.1:51321",
		APIToken:           "api-token",
		ControllerEndpoint: "127.0.0.1:51322",
		ControllerSecret:   "controller-secret",
		MixedPort:          17890,
		NoSystemProxy:      true,
		StartedAt:          time.Now().Truncate(time.Second),
	}
	if err := Write(dir, want); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.PID != want.PID || got.APIEndpoint != want.APIEndpoint ||
		got.APIToken != want.APIToken ||
		got.ControllerEndpoint != want.ControllerEndpoint ||
		got.ControllerSecret != want.ControllerSecret ||
		got.MixedPort != want.MixedPort ||
		got.NoSystemProxy != want.NoSystemProxy {
		t.Fatalf("round trip: got %+v, want %+v", got, want)
	}

	// Writing again replaces the previous file rather than appending.
	want.MixedPort = 17891
	if err := Write(dir, want); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	got, err = Read(dir)
	if err != nil {
		t.Fatalf("second Read: %v", err)
	}
	if got.MixedPort != 17891 {
		t.Fatalf("second write: got port %d, want 17891", got.MixedPort)
	}

	// No temporary files may be left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != FileName {
			t.Fatalf("stray file left in data dir: %s", e.Name())
		}
	}

	if err := Remove(dir); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file still present after Remove: %v", err)
	}
	if err := Remove(dir); err != nil {
		t.Fatalf("Remove twice: %v", err)
	}
}

func TestWriteCreatesDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	if err := Write(dir, Info{PID: 1}); err != nil {
		t.Fatalf("Write into new dir: %v", err)
	}
	if _, err := Read(dir); err != nil {
		t.Fatalf("Read back: %v", err)
	}
}
