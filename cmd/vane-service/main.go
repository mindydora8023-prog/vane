// Command vane-service is Vane's elevated network service.
//
// It exists for exactly one reason: a TUN device needs administrator rights, and asking
// for them on every toggle is not a switch, it is a chore. Installed once behind a single
// prompt, it turns TUN on and off over a local named pipe whose ACL names this user.
//
// What it will not do is as important as what it does:
//
//   - It runs only the engine inside its own directory, after the digest matches
//     resources\manifest.json. A request carries a config, never a path.
//   - It refuses anything that is not TUN mode. There is no reason to run an elevated
//     program for a system-proxy engine.
//   - It watches the caller's process and stops the engine when it goes, so a crashed
//     core cannot leave a machine whose traffic is routed to a dead port.
//
// Nothing here registers a service unless asked with -install, and nothing asks for
// elevation on its own.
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

	"github.com/vane-proxy/vane/core/service"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.0.0-dev"

func main() {
	var (
		install      = flag.Bool("install", false, "install the service (asks for elevation once)")
		uninstall    = flag.Bool("uninstall", false, "remove the service")
		runForever   = flag.Bool("run", false, "run the pipe server in the foreground, for debugging")
		showVersion  = flag.Bool("version", false, "print the version and exit")
		userSID      = flag.String("user-sid", "", "the SID whose client may use the pipe (default: this account)")
		pipeName     = flag.String("pipe", service.DefaultPipeName, "the pipe to serve on")
		noVerify     = flag.Bool("no-verify-digest", false,
			"skip the engine digest check (development only; leaves the service running an unverified binary)")
	)
	flag.Parse()

	logger := log.New(os.Stderr, "vane-service: ", log.LstdFlags|log.Lmsgprefix)
	logger.Printf("version %s", version)

	if *showVersion {
		fmt.Println("vane-service", version)
		return
	}

	exePath, err := os.Executable()
	if err != nil {
		fatal(logger, "cannot find my own path: %v", err)
	}
	serviceDir := filepath.Dir(exePath)
	opts := serveOptions{
		ServiceDir:   serviceDir,
		PipeName:     *pipeName,
		UserSID:      *userSID,
		VerifyDigest: !*noVerify,
		Log:          logger,
	}

	switch {
	case *install:
		if err := runInstall(exePath, *userSID, logger); err != nil {
			fatal(logger, "%v", err)
		}
		logger.Printf("installed; TUN can now be turned on without another prompt")

	case *uninstall:
		if err := service.NewSCMBackend().Uninstall(); err != nil {
			fatal(logger, "%v", err)
		}
		logger.Printf("removed; TUN is no longer available until it is installed again")

	case *runForever:
		// The foreground path is what a developer uses: it needs elevation, but it does
		// not need the SCM, so a broken registration cannot hide a broken pipe.
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := serve(ctx, opts); err != nil {
			fatal(logger, "%v", err)
		}

	default:
		// Started by the SCM. The stop channel comes from the handler, which is how a
		// service shutdown reaches the pipe loop.
		if err := service.RunService(func(stop <-chan struct{}) error {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				<-stop
				cancel()
			}()
			return serve(ctx, opts)
		}); err != nil {
			fatal(logger, "%v", err)
		}
	}
}

// serveOptions is what the pipe loop needs.
type serveOptions struct {
	ServiceDir   string
	PipeName     string
	UserSID      string
	VerifyDigest bool
	Log          *log.Logger
}

// serve builds the supervisor and runs the pipe loop until ctx is cancelled.
func serve(ctx context.Context, opts serveOptions) error {
	sid := opts.UserSID
	if sid == "" {
		resolved, err := service.CurrentUserSID()
		if err != nil {
			return fmt.Errorf("cannot determine the account the pipe should admit: %w", err)
		}
		sid = resolved
	}
	sddl, err := service.BuildPipeSDDL(sid)
	if err != nil {
		return err
	}

	// The expected digest comes from the manifest, which is the lockfile for the
	// downloaded engine. A service that runs an unverified executable is a service that
	// can be replaced by writing to the install folder.
	expected := ""
	if opts.VerifyDigest {
		_, manifest := service.ResolveServiceAssets(opts.ServiceDir)
		digest, err := service.ExpectedEngineSHA256FromManifest(manifest)
		if err != nil {
			return fmt.Errorf("cannot verify the engine: %w", err)
		}
		expected = digest
	} else {
		opts.Log.Printf("WARNING: the engine digest is not verified; this must not be a release run")
	}

	workDir, err := service.ServiceWorkDir(opts.ServiceDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return fmt.Errorf("create service work dir: %w", err)
	}
	if service.Elevated() {
		if err := service.DefaultACLSetter().LockDir(workDir, service.BuildWorkDirSDDL()); err != nil {
			if opts.VerifyDigest {
				return fmt.Errorf("lock service work dir: %w", err)
			}
			opts.Log.Printf("WARNING: could not lock work dir: %v", err)
		}
	}

	supervisor := service.NewSupervisor(service.Config{
		ServiceDir:     opts.ServiceDir,
		ExpectedSHA256: expected,
		Version:        version,
		VerifyDigest:   opts.VerifyDigest,
		Log:            opts.Log.Printf,
	})

	listener, err := service.Listen(opts.PipeName, sddl)
	if err != nil {
		return err
	}
	defer listener.Close()
	opts.Log.Printf("serving on %s", opts.PipeName)

	serveErr := service.Serve(ctx, listener, supervisor.Handle)

	stopCtx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStop()
	if resp := supervisor.Handle(stopCtx, service.Request{Op: service.OpStop}); !resp.OK {
		opts.Log.Printf("stop engine on shutdown: %s", resp.Error)
	}
	return serveErr
}

// runInstall stages the portable folder into ProgramData and registers the service.
func runInstall(exePath, userSID string, logger *log.Logger) error {
	if !service.Elevated() {
		return fmt.Errorf("installing a service needs administrator rights; " +
			"run this from an elevated prompt, or install from Vane's settings, which asks once")
	}
	sid := userSID
	if sid == "" {
		resolved, err := service.CurrentUserSID()
		if err != nil {
			return fmt.Errorf("cannot determine which account the pipe should admit: %w", err)
		}
		sid = resolved
	}
	logger.Printf("staging %s into %s", exePath, service.DefaultInstallDir())
	staged, err := service.StageAndInstall(service.StageInstallOptions{
		SourceExe: exePath,
		TargetDir: service.DefaultInstallDir(),
		UserSID:   sid,
		Version:   version,
		Backend:   service.NewSCMBackend(),
	})
	if err != nil {
		return err
	}
	logger.Printf("registered %s", staged)
	return nil
}

// fatal prints and exits. A service that returns an error to the SCM reports it as a
// crash, which is less useful than a line in the event log.
func fatal(logger *log.Logger, format string, args ...any) {
	logger.Printf(format, args...)
	os.Exit(1)
}
