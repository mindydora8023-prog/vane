// Package buildinfo defines Vane 2.0 version metadata and compile-time
// isolation defaults between production and --dev execution profiles.
//
// During Vane 2.0 development, --dev strictly isolates ports, named pipes,
// data directories, Windows service names, Android application IDs, and system
// proxy mutation so an active v0.6.0 installation on 17890 is never disrupted.
package buildinfo

import (
	"os"
	"path/filepath"
)

// Version is overridden at release build time via:
//
//	-ldflags "-X github.com/vane-proxy/vane/core/buildinfo.Version=<semver>"
var Version = "2.0.0-alpha.1"

const (
	// Production profile defaults (cutover target; never used under --dev).
	ProdMixedPort     uint16 = 17890
	ProdPipeName             = `\\.\pipe\vane`
	ProdServiceName          = "VaneServiceV2"
	ProdDataDirName          = "Vane"
	ProdNoSystemProxy        = false
	ProdAndroidAppID         = "dev.vane.android"

	// Development (--dev) profile defaults (safe parallel execution alongside v0.6.0).
	DevMixedPort     uint16 = 17891
	DevPipeName             = `\\.\pipe\vane-dev`
	DevServiceName          = "VaneServiceDev"
	DevDataDirName          = "VaneDev"
	DevNoSystemProxy        = true
	DevAndroidAppID         = "dev.vane.android.dev"
)

// Profile holds resolved runtime endpoint and isolation defaults for a process.
type Profile struct {
	Dev           bool
	MixedPort     uint16
	PipeName      string
	ServiceName   string
	DataDirName   string
	DataDir       string
	NoSystemProxy bool
	AndroidAppID  string
}

// DefaultProfile resolves the production or --dev profile using %LOCALAPPDATA%.
func DefaultProfile(dev bool) Profile {
	return ResolveProfile(dev, os.Getenv("LOCALAPPDATA"))
}

// ResolveProfile resolves the production or --dev profile against an explicit
// localAppData root directory (e.g., C:\Users\<user>\AppData\Local).
func ResolveProfile(dev bool, localAppData string) Profile {
	if dev {
		return Profile{
			Dev:           true,
			MixedPort:     DevMixedPort,
			PipeName:      DevPipeName,
			ServiceName:   DevServiceName,
			DataDirName:   DevDataDirName,
			DataDir:       joinDataDir(localAppData, DevDataDirName),
			NoSystemProxy: DevNoSystemProxy,
			AndroidAppID:  DevAndroidAppID,
		}
	}
	return Profile{
		Dev:           false,
		MixedPort:     ProdMixedPort,
		PipeName:      ProdPipeName,
		ServiceName:   ProdServiceName,
		DataDirName:   ProdDataDirName,
		DataDir:       joinDataDir(localAppData, ProdDataDirName),
		NoSystemProxy: ProdNoSystemProxy,
		AndroidAppID:  ProdAndroidAppID,
	}
}

func joinDataDir(base, leaf string) string {
	if base == "" {
		return leaf
	}
	return filepath.Join(base, leaf)
}
