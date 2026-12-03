// Command vane is the command line: it talks to a running vane-core over the
// local API so scripts and agents can read status and, with approval, change
// things. `vane mcp` bridges an agent's stdio to the core's MCP server.
//
// Phase 0 only wires the version banner; Phase 2 fills in the subcommands.
package main

import (
	"flag"
	"fmt"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.0.0-dev"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("vane", version)
		return
	}
	fmt.Println("vane", version, "(phase 0: subcommands are not wired yet)")
}
