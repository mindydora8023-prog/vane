module github.com/vane-proxy/vane/android-bridge

go 1.24

require github.com/vane-proxy/vane/core v0.0.0

replace github.com/vane-proxy/vane/core => ../../core

// This is the only Vane module that may depend on github.com/metacubex/mihomo.
// It is deliberately separate so that core/ and cmd/ stay buildable without
// mihomo, on their own Go version. The dependency is added in Phase 3 together
// with the embedded engine, not before: a Phase 0 checkout should need no
// network to build the Windows side.
