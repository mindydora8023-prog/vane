package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vane-proxy/vane/core/buildinfo"
	coresync "github.com/vane-proxy/vane/core/sync"
	"github.com/vane-proxy/vane/desktop/internal/win32shell"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	win32shell.EnsurePerMonitorV2DPI()

	flags, prof, err := ParseDesktopFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "vane-desktop: %v\n", err)
		os.Exit(2)
	}
	if flags.ShowVersion {
		fmt.Printf("vane-desktop %s\n", buildinfo.Version)
		return
	}

	// The desktop runs as the interactive user and can decrypt legacy
	// user-scoped DPAPI blobs. Upgrade them before connecting so the
	// LocalSystem VaneServiceV2 can read the same device-local credentials.
	migrateLegacyDeviceSecrets(prof.DataDir)

	app := NewDesktopApp(DesktopAppOptions{
		Flags:   flags,
		Profile: prof,
	})

	lockID := "vane-desktop-v2-prod"
	if flags.Dev {
		lockID = "vane-desktop-v2-dev"
	}
	wvDataDir := filepath.Join(prof.DataDir, "webview2")

	bgR, bgG, bgB := uint8(243), uint8(244), uint8(246)
	if !win32shell.ReadSystemLightTheme() {
		bgR, bgG, bgB = 24, 26, 31
	}

	err = wails.Run(&options.App{
		Title:             windowTitle,
		Width:             608,
		Height:            860,
		MinWidth:          425,
		MinHeight:         620,
		Frameless:         true,
		CSSDragProperty:   "--wails-draggable",
		CSSDragValue:      "drag",
		StartHidden:       flags.Minimized,
		HideWindowOnClose: true,
		BackgroundColour:  &options.RGBA{R: bgR, G: bgG, B: bgB, A: 0},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: lockID,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowWindow()
			},
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind: []any{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         windows.Mica,
			Theme:                windows.SystemDefault,
			WebviewUserDataPath:  wvDataDir,
			DisablePinchZoom:     true,
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "vane-desktop: %v\n", err)
		os.Exit(1)
	}
}

func migrateLegacyDeviceSecrets(dataDir string) {
	if dataDir == "" {
		return
	}
	box := coresync.NewPlatformSecretBox()
	for _, name := range []string{"sync-secrets.bin", "tailscale-authkey.bin"} {
		if err := coresync.MigrateLegacySealedFile(box, filepath.Join(dataDir, name)); err != nil {
			fmt.Fprintf(os.Stderr, "vane-desktop: migrate %s: %v\n", name, err)
		}
	}
}
