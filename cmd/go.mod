module github.com/vane-proxy/vane/cmd

go 1.24.0

require github.com/vane-proxy/vane/core v0.0.0

require (
	github.com/gorilla/websocket v1.5.3 // indirect
	golang.org/x/crypto v0.33.0 // indirect
	golang.org/x/sys v0.31.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/vane-proxy/vane/core => ../core

// This module must not depend on github.com/metacubex/mihomo. The embedded
// engine lives in ./android-bridge, which is a module of its own so that the
// Windows binaries are never dragged onto mihomo's dependency tree or Go
// version floor. core/engine/driver_test.go fails if the dependency returns.
