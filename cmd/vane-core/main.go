// Command vane-core is the Windows background core: config and providers,
// routing, the engine, monitoring, sync, the local API, and the MCP server.
//
// Phase 0 only wires the version banner; Phase 1A fills in the loops.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/vane-proxy/vane/core/runtimeinfo"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.0.0-dev"

func main() {
	noSystemProxy := flag.Bool("no-system-proxy", false,
		"never read or write the Windows system proxy (required when developing)")
	dataDir := flag.String("data-dir", "", "data directory (default: the user's Vane data folder)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("vane-core", version)
		return
	}

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}

	fmt.Fprintf(os.Stderr, "vane-core %s\n", version)
	fmt.Fprintf(os.Stderr, "data dir: %s\n", dir)
	fmt.Fprintf(os.Stderr, "runtime file: %s\n", runtimeinfo.Path(dir))
	if *noSystemProxy {
		fmt.Fprintln(os.Stderr, "system proxy: untouched (--no-system-proxy)")
	}
	fmt.Fprintln(os.Stderr, "phase 0: core loops are not wired yet")
}

// defaultDataDir is %LOCALAPPDATA%\Vane, or a folder beside the home directory
// where LOCALAPPDATA is missing.
func defaultDataDir() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return base + `\Vane`
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".vane"
	}
	return home + `\.vane`
}
