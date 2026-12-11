package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/ipc"
)

func main() {
	os.Exit(runMain(os.Args[1:], os.Stdout, os.Stderr))
}

func runMain(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch strings.TrimSpace(args[0]) {
		case "version", "--version", "-version", "-v":
			fmt.Fprintf(stdout, "vaned %s\n", buildinfo.Version)
			return 0
		case "help", "--help", "-help", "-h":
			printVanedUsage(stdout)
			return 0
		case "run":
			if err := cmdRun(args[1:], stdout, stderr); err != nil {
				fmt.Fprintf(stderr, "vaned run: %v\n", err)
				return 1
			}
			return 0
		case "install":
			if err := cmdInstall(args[1:], stdout, stderr); err != nil {
				fmt.Fprintf(stderr, "vaned install: %v\n", err)
				return 1
			}
			return 0
		case "uninstall":
			if err := cmdUninstall(args[1:], stdout, stderr); err != nil {
				fmt.Fprintf(stderr, "vaned uninstall: %v\n", err)
				return 1
			}
			return 0
		}
	}

	// Top-level flags: `vaned --dev [--data-dir ...] [--assets-dir ...] [--pipe ...] [--port ...]`
	// or `vaned --version`.
	fs := flag.NewFlagSet("vaned", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dev := fs.Bool("dev", false, "run foreground development daemon (forced NoSystemProxy)")
	showVersion := fs.Bool("version", false, "print version and exit")
	dataDir := fs.String("data-dir", "", "override data directory")
	assetsDir := fs.String("assets-dir", "", "override rules/assets directory")
	pipeName := fs.String("pipe", "", "override Named Pipe path")
	port := fs.Uint("port", 0, "override local mixed proxy port")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "vaned %s\n", buildinfo.Version)
		return 0
	}
	if !*dev {
		printVanedUsage(stderr)
		return 2
	}
	if *port > 65535 {
		fmt.Fprintln(stderr, "vaned: --port must be <= 65535")
		return 2
	}

	prof := buildinfo.DefaultProfile(true)
	prof.NoSystemProxy = true // Forced true in --dev!
	if strings.TrimSpace(*dataDir) != "" {
		prof.DataDir = strings.TrimSpace(*dataDir)
	}
	if strings.TrimSpace(*pipeName) != "" {
		prof.PipeName = strings.TrimSpace(*pipeName)
	}
	if *port > 0 {
		prof.MixedPort = uint16(*port)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(stdout, "vaned %s running in --dev foreground mode (pipe=%s port=%d data-dir=%s no-sysproxy=true)\n",
		buildinfo.Version, prof.PipeName, prof.MixedPort, prof.DataDir)

	if err := RunDaemon(ctx, DaemonConfig{
		Profile:       prof,
		DataDir:       prof.DataDir,
		AssetsDir:     *assetsDir,
		PipeName:      prof.PipeName,
		MixedPort:     prof.MixedPort,
		NoSystemProxy: true,
	}); err != nil {
		fmt.Fprintf(stderr, "vaned --dev: %v\n", err)
		return 1
	}
	return 0
}

func cmdRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("vaned run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dev := fs.Bool("dev", false, "use --dev isolation defaults")
	userSID := fs.String("user-sid", "", "explicit interactive Windows user SID for Named Pipe DACL and Session 0 proxy cleanup")
	dataDir := fs.String("data-dir", "", "absolute data directory path")
	assetsDir := fs.String("assets-dir", "", "absolute rules/assets directory path")
	pipeName := fs.String("pipe", "", "override Named Pipe path")
	port := fs.Uint("port", 0, "override local mixed proxy port")
	noSysProxy := fs.Bool("no-system-proxy", false, "disable WinINet system proxy mutations")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *port > 65535 {
		return errors.New("--port must be <= 65535")
	}

	prof := buildinfo.DefaultProfile(*dev)
	if strings.TrimSpace(*dataDir) != "" {
		prof.DataDir = strings.TrimSpace(*dataDir)
	}
	if strings.TrimSpace(prof.DataDir) == "" {
		return errors.New("--data-dir is required")
	}
	if strings.TrimSpace(*pipeName) != "" {
		prof.PipeName = strings.TrimSpace(*pipeName)
	}
	if *port > 0 {
		prof.MixedPort = uint16(*port)
	}
	effectiveNoSysProxy := prof.Dev || prof.NoSystemProxy || *noSysProxy
	prof.NoSystemProxy = effectiveNoSysProxy

	isSvc := detectWindowsService()
	if isSvc && strings.TrimSpace(*userSID) == "" {
		return errors.New("--user-sid is required when running under Windows SCM")
	}

	cfg := DaemonConfig{
		Profile:        prof,
		UserSID:        strings.TrimSpace(*userSID),
		DataDir:        prof.DataDir,
		AssetsDir:      strings.TrimSpace(*assetsDir),
		PipeName:       prof.PipeName,
		MixedPort:      prof.MixedPort,
		NoSystemProxy:  effectiveNoSysProxy,
		WindowsService: isSvc,
	}

	if isSvc {
		return runWindowsService(prof.ServiceName, cfg)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(stdout, "vaned %s running in foreground (pipe=%s port=%d data-dir=%s no-sysproxy=%v)\n",
		buildinfo.Version, prof.PipeName, prof.MixedPort, prof.DataDir, effectiveNoSysProxy)
	return RunDaemon(ctx, cfg)
}

func cmdInstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("vaned install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	userSID := fs.String("user-sid", "", "explicit interactive Windows user SID (auto-detected when omitted)")
	dataDir := fs.String("data-dir", "", "data directory path (resolved to absolute path)")
	assetsDir := fs.String("assets-dir", "", "assets directory path (resolved to absolute path)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	plan, err := PrepareInstallPlan(InstallInput{
		UserSID:   *userSID,
		DataDir:   *dataDir,
		AssetsDir: *assetsDir,
	})
	if err != nil {
		return err
	}
	if err := ExecuteInstall(plan, ipc.DefaultACLSetter(), defaultSCMBackend()); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "installed and started %s (user-sid=%s data-dir=%s)\n",
		plan.ServiceName, plan.UserSID, plan.DataDir)
	return nil
}

func cmdUninstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("vaned uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if err := defaultSCMBackend().Uninstall(buildinfo.ProdServiceName); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "uninstalled %s\n", buildinfo.ProdServiceName)
	return nil
}

func printVanedUsage(w io.Writer) {
	fmt.Fprintf(w, `vaned %s — Vane 2.0 Windows daemon & service

Usage:
  vaned --version
  vaned --dev [--data-dir <dir>] [--assets-dir <dir>] [--pipe <name>] [--port <port>]
  vaned run --user-sid <SID> --data-dir <absPath> [--assets-dir <absPath>] [--pipe <name>] [--port <port>] [--no-system-proxy]
  vaned install [--user-sid <SID>] [--data-dir <absPath>] [--assets-dir <absPath>]
  vaned uninstall
`, buildinfo.Version)
}
