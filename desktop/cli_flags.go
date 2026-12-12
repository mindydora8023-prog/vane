package main

import (
	"errors"
	"strings"

	"github.com/vane-proxy/vane/core/buildinfo"
)

// DesktopFlags holds command-line options for vane-desktop.exe.
type DesktopFlags struct {
	Dev         bool
	PipeName    string
	Minimized   bool
	ShowVersion bool
}

// ParseDesktopFlags parses --dev, --pipe, --minimized, and --version flags,
// resolving default profile values via core/buildinfo.
func ParseDesktopFlags(args []string) (DesktopFlags, buildinfo.Profile, error) {
	var f DesktopFlags
	for i := 0; i < len(args); i++ {
		a := strings.TrimSpace(args[i])
		if a == "" {
			continue
		}
		switch {
		case a == "--dev" || a == "-dev":
			f.Dev = true
		case a == "--minimized" || a == "-minimized" || a == "--silent":
			f.Minimized = true
		case a == "--version" || a == "-version" || a == "-v":
			f.ShowVersion = true
		case a == "--pipe" || a == "-pipe":
			if i+1 >= len(args) {
				return f, buildinfo.Profile{}, errors.New("--pipe requires a Named Pipe path")
			}
			i++
			f.PipeName = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--pipe="):
			f.PipeName = strings.TrimSpace(strings.TrimPrefix(a, "--pipe="))
		case strings.HasPrefix(a, "-pipe="):
			f.PipeName = strings.TrimSpace(strings.TrimPrefix(a, "-pipe="))
		}
	}

	prof := buildinfo.DefaultProfile(f.Dev)
	if f.PipeName == "" {
		f.PipeName = prof.PipeName
	} else {
		prof.PipeName = f.PipeName
	}
	return f, prof, nil
}
