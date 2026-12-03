// Command vane-core is Vane's background core: it owns the settings, compiles the
// routing, runs the engine as a child process, serves the local API, and puts the
// machine back the way it found it on the way out.
//
// Two habits in here matter more than the rest:
//
//   - Every run says on stderr what it is doing to the machine. A core that
//     silently points the system proxy somewhere is impossible to debug.
//   - --no-system-proxy exists for exactly this reason. Every development and test
//     run uses it, so no experiment can leave this machine without a network.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/app"
)

// version is set at build time: -ldflags "-X main.version=...".
var version = "0.0.0-dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "vane-core:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		dataDir       = flag.String("data-dir", "", "data directory (default: %LOCALAPPDATA%\\Vane)")
		assetsDir     = flag.String("assets-dir", "", "rule data and engine directory (default: ./resources)")
		binaryPath    = flag.String("binary", "", "engine executable (default: <assets-dir>/bin/mihomo.exe)")
		noSystemProxy = flag.Bool("no-system-proxy", false,
			"never read or write the Windows system proxy (required for development)")
		mixedPort = flag.Int("mixed-port", 0,
			"override the local proxy port (0 uses the saved setting)")
		showVersion = flag.Bool("version", false, "print the version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println("vane-core", version)
		return nil
	}

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}
	assets := *assetsDir
	if assets == "" {
		assets = defaultAssetsDir()
	}
	enginePath := *binaryPath
	if enginePath == "" {
		enginePath = filepath.Join(assets, "bin", "mihomo.exe")
	}

	logger := log.New(os.Stderr, "vane-core: ", log.LstdFlags|log.Lmsgprefix)
	logger.Printf("version %s", version)
	logger.Printf("data:   %s", dir)
	logger.Printf("assets: %s", assets)
	logger.Printf("engine: %s", enginePath)
	if *noSystemProxy {
		// Said loudly, because a run without it may change this machine's proxy.
		logger.Printf("system proxy: UNTOUCHED (--no-system-proxy)")
	} else {
		logger.Printf("system proxy: managed by this run (WinINet) — use --no-system-proxy to avoid")
	}

	a, err := app.New(app.Options{
		DataDir:       dir,
		AssetsDir:     assets,
		BinaryPath:    enginePath,
		NoSystemProxy: *noSystemProxy,
		MixedPort:     *mixedPort,
		Version:       version,
		Log:           logger,
	})
	if err != nil {
		return err
	}

	startCtx, cancelStart := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelStart()
	if err := a.Start(startCtx); err != nil {
		return err
	}

	// The server is built with a token and bound before runtime.json is written, so
	// the published address is the one that is really listening.
	token := app.NewToken()
	srv, err := api.NewServer(a, a.Monitor(), token)
	if err != nil {
		return err
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		return err
	}
	if err := a.PublishRuntime(srv.Addr(), token); err != nil {
		return err
	}
	logger.Printf("api:    http://%s (token in runtime.json)", srv.Addr())
	logger.Printf("proxy:  127.0.0.1:%d", a.MixedPort())

	// Wait for a signal or the API's shutdown endpoint, whichever comes first.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)

	select {
	case <-signals:
		logger.Printf("signal received, shutting down")
	case <-a.Done():
		logger.Printf("shutdown requested over the API")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := srv.Close(shutdownCtx); err != nil {
		logger.Printf("close api: %v", err)
	}
	if err := a.Shutdown(shutdownCtx); err != nil {
		return err
	}
	logger.Printf("stopped")
	return nil
}

// defaultDataDir is %LOCALAPPDATA%\Vane, or a folder beside the home directory
// where LOCALAPPDATA is missing.
func defaultDataDir() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, "Vane")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".vane"
	}
	return filepath.Join(home, ".vane")
}

// defaultAssetsDir looks for the resources folder beside the executable first and
// in the working directory second, so a development run from the repo root and an
// installed run both find the rule data.
func defaultAssetsDir() string {
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "resources")
		if hasEngine(candidate) {
			return candidate
		}
	}
	if hasEngine("resources") {
		return "resources"
	}
	return "resources"
}

// hasEngine reports whether a directory looks like the assets folder.
func hasEngine(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "bin", "mihomo.exe"))
	return err == nil
}
