package main

import (
	"flag"
	"fmt"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/engine"
)

func main() {
	dev := flag.Bool("dev", false, "run with isolated Vane 2.0 development profile")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	_ = engine.NewContext
	prof := buildinfo.DefaultProfile(*dev)
	if *showVersion {
		fmt.Printf("vaned %s\n", buildinfo.Version)
		return
	}
	fmt.Printf("vaned %s (dev=%v port=%d pipe=%s no-sysproxy=%v)\n",
		buildinfo.Version, prof.Dev, prof.MixedPort, prof.PipeName, prof.NoSystemProxy)
}
