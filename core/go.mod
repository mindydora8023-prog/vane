module github.com/vane-proxy/vane/core

go 1.24.0

require (
	github.com/gorilla/websocket v1.5.3
	golang.org/x/sys v0.31.0
	gopkg.in/yaml.v3 v3.0.1
)

require golang.org/x/crypto v0.33.0 // indirect

// No github.com/metacubex/mihomo here, ever: the Windows binaries must build
// without it. core/engine/driver_test.go enforces that.
