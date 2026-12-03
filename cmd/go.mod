module github.com/vane-proxy/vane/cmd

go 1.24

require github.com/vane-proxy/vane/core v0.0.0

replace github.com/vane-proxy/vane/core => ../core

// This module must not depend on github.com/metacubex/mihomo. The embedded
// engine lives in ./android-bridge, which is a module of its own so that the
// Windows binaries are never dragged onto mihomo's dependency tree or Go
// version floor. core/engine/driver_test.go fails if the dependency returns.
