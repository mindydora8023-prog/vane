// Command vane-service is the small elevated Windows service that runs TUN's
// engine, so turning TUN on and off does not prompt for an administrator every
// time.
//
// It is installed once, from Settings, behind a single UAC prompt. It then
// accepts start and stop requests over a local named pipe whose ACL allows the
// current user, Administrators and SYSTEM only, and only ever launches the
// engine binary from its own protected directory, after checking its SHA-256.
// The engine runs in a job object that kills it when Vane's core ends.
//
// Phase 0 only wires the version banner; Phase 2 fills in the service.
package main

import (
	"flag"
	"fmt"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.0.0-dev"

func main() {
	install := flag.Bool("install", false, "install the service (asks for elevation once)")
	uninstall := flag.Bool("uninstall", false, "remove the service")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("vane-service", version)
		return
	}
	switch {
	case *install:
		fmt.Fprintln(os.Stderr, "phase 0: service installation is not wired yet")
	case *uninstall:
		fmt.Fprintln(os.Stderr, "phase 0: service removal is not wired yet")
	default:
		fmt.Fprintln(os.Stderr, "phase 0: the service loop is not wired yet")
	}
}
