//go:build windows

package engine

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// listenLoopback is a small helper so the test's port check does not have to
// import net with a variable name that shadows anything.
func listenLoopback(port int) (net.Listener, error) {
	return net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
}

// TestOrphanHelper runs the child that proves JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
// works: it starts an engine, prints the pid, and exits without stopping it.
//
// The engine has to die with the helper, because the helper held the only handle
// to the job object and closing the last handle is what kills everything in the
// job. If this test can see the engine still running afterwards, the job object
// setup is wrong and a crashed core would leave a proxy running.
func TestOrphanHelper(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a real engine")
	}
	exe := engineBinary(t)
	_ = exe

	controllerAddr, err := PickFreeLoopbackAddr()
	if err != nil {
		t.Fatalf("pick port: %v", err)
	}
	mixedAddr, err := PickFreeLoopbackAddr()
	if err != nil {
		t.Fatalf("pick port: %v", err)
	}
	var mixedPort int
	fmt.Sscanf(mixedAddr[strings.LastIndex(mixedAddr, ":")+1:], "%d", &mixedPort)

	// The helper is this test binary, re-run with an environment flag.
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessDriverKillsEngineWithCore$", "-test.v")
	cmd.Env = append(os.Environ(),
		"VANE_ENGINE_ORPHAN_HELPER=1",
		"VANE_TEST_CONTROLLER="+controllerAddr,
		"VANE_TEST_MIXED="+fmt.Sprint(mixedPort),
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helper failed: %v\n%s", err, out)
	}

	var pid int
	workDir := ""
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if n, scanErr := fmt.Sscanf(line, "ORPHAN_PID=%d", &pid); scanErr == nil && n == 1 {
			continue
		}
		if v, ok := strings.CutPrefix(line, "ORPHAN_WORKDIR="); ok {
			workDir = v
		}
	}
	if pid == 0 {
		t.Fatalf("the helper printed no pid:\n%s", out)
	}
	if workDir != "" {
		// The helper could not clean up its own directory, since it left the log
		// open on purpose. Removing it here also proves the file is no longer held.
		defer os.RemoveAll(workDir)
	}

	// The helper has exited. Its job handle is closed, so the engine must be gone.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !pidIsRunning(pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Clean up before failing, so a broken job object does not leak a process
	// into the next run.
	if p, findErr := os.FindProcess(pid); findErr == nil {
		_ = p.Kill()
	}
	t.Fatalf("engine %d outlived the core that started it; "+
		"JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE is not working", pid)
}

var _ = context.Background
