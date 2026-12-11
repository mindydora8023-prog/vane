package main

import (
	"flag"
	"fmt"

	"github.com/vane-proxy/vane/core/buildinfo"
)

func main() {
	dev := flag.Bool("dev", false, "connect to isolated Vane 2.0 development daemon")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	prof := buildinfo.DefaultProfile(*dev)
	if *showVersion {
		fmt.Printf("vane %s\n", buildinfo.Version)
		return
	}
	fmt.Printf("vane %s (dev=%v pipe=%s)\n", buildinfo.Version, prof.Dev, prof.PipeName)
}
