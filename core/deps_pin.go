//go:build tools

// Package core pins direct Phase 1/2 module dependencies in go.mod before full
// consumer packages land, ensuring go mod tidy preserves them without compiling
// dead code into production binaries.
package core

import (
	_ "golang.org/x/crypto/chacha20poly1305"
	_ "golang.org/x/sys/cpu"
	_ "gopkg.in/yaml.v3"
)
