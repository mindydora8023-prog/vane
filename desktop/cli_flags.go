package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/vane-proxy/vane/core/buildinfo"
)

// DesktopFlags holds command-line options for vane-desktop.exe.
type DesktopFlags struct {
	Dev           bool
	PipeName      string
	DataDir       string
	NoSystemProxy bool
	Minimized     bool
	ShowVersion   bool
}

// ParseDesktopFlags parses --dev, --pipe, --data-dir, --no-system-proxy,
// --minimized, and --version flags, resolving default profile values via core/buildinfo.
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
		case a == "--no-system-proxy" || a == "-no-system-proxy":
			f.NoSystemProxy = true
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
		case a == "--data-dir" || a == "-data-dir":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return f, buildinfo.Profile{}, errors.New("--data-dir requires a directory path")
			}
			i++
			f.DataDir = filepath.Clean(strings.TrimSpace(args[i]))
		case strings.HasPrefix(a, "--data-dir="):
			raw := strings.TrimSpace(strings.TrimPrefix(a, "--data-dir="))
			if raw == "" {
				return f, buildinfo.Profile{}, errors.New("--data-dir requires a directory path")
			}
			f.DataDir = filepath.Clean(raw)
		case strings.HasPrefix(a, "-data-dir="):
			raw := strings.TrimSpace(strings.TrimPrefix(a, "-data-dir="))
			if raw == "" {
				return f, buildinfo.Profile{}, errors.New("--data-dir requires a directory path")
			}
			f.DataDir = filepath.Clean(raw)
		}
	}

	prof := buildinfo.DefaultProfile(f.Dev)
	if f.PipeName == "" {
		f.PipeName = prof.PipeName
	} else {
		prof.PipeName = f.PipeName
	}
	if f.DataDir != "" {
		prof.DataDir = f.DataDir
	}
	if f.NoSystemProxy {
		prof.NoSystemProxy = true
	}
	return f, prof, nil
}
