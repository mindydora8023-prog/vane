//go:build windows

package service

// The Windows named pipe, in both directions.
//
// A named pipe rather than a TCP socket is the whole security argument: a pipe has a
// security descriptor, so the ACL built from the user's SID is enforced by the kernel on
// every connect attempt. A loopback TCP port cannot do that - any process on the machine
// could connect, and the only remaining check would be a token the client also holds.
//
// Two flags matter more than the rest:
//
//   - PIPE_REJECT_REMOTE_CLIENTS stops a share such as \\otherpc\pipe\vane-service-v1
//     from reaching this. Named pipes are reachable over SMB by default on Windows, and
//     an elevated service is exactly what should not be.
//   - FILE_FLAG_FIRST_PIPE_INSTANCE makes a second service fail to bind instead of
//     sharing the name. Two supervisors on one pipe would answer each other's callers.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pipeAccessDuplex = 0x00000003 // PIPE_ACCESS_DUPLEX
	pipeTypeByte     = 0x00000000
	pipeReadmodeByte = 0x00000000
	pipeWait         = 0x00000000
	// PIPE_REJECT_REMOTE_CLIENTS is 0x00000008; x/sys/windows does not name it.
	pipeRejectRemoteClients = 0x00000008
	// PIPE_UNLIMITED_INSTANCES.
	pipeUnlimitedInstances = 255
	// FILE_FLAG_FIRST_PIPE_INSTANCE refuses to share the name with another server.
	fileFlagFirstPipeInstance = 0x00080000

	pipeBufferSize = 64 << 10
	// pipeConnectTimeout bounds how long a client waits for a busy service.
	pipeConnectTimeout = 5 * time.Second
)

var (
	modkernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePipe          = modkernel32.NewProc("CreateNamedPipeW")
	procConnectPipe         = modkernel32.NewProc("ConnectNamedPipe")
	procWaitNamed           = modkernel32.NewProc("WaitNamedPipeW")
	procDisconnectEx        = modkernel32.NewProc("DisconnectNamedPipe")
	procGetPipeClientProcID = modkernel32.NewProc("GetNamedPipeClientProcessId")
)

// pipeListener accepts connections on one named pipe.
type pipeListener struct {
	name string
	// handle is the listening instance waiting for the next Accept call.
	handle windows.Handle
	// closeEvent is a manual-reset event signalled by Close to wake an Accept blocked
	// in ConnectNamedPipe so Accept cancels and closes its exclusively owned handle.
	closeEvent windows.Handle
	// accepting counts goroutines currently inside connectNamedPipe using closeEvent.
	accepting int
	// sddl is kept so a new instance is created with the same ACL.
	sddl string
	mu   sync.Mutex
	// closed stops the accept loop.
	closed bool
}

// Listen creates the pipe and its first instance.
//
// The SDDL is required: an empty descriptor would leave the pipe with the default ACL,
// which on a service running as SYSTEM includes far more than one user.
func Listen(name, sddl string) (Listener, error) {
	if name == "" {
		return nil, errors.New("service: no pipe name")
	}
	if sddl == "" {
		return nil, errors.New("service: no pipe security descriptor")
	}

	closeEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("service: create pipe close event: %w", err)
	}
	handle, err := createPipeInstance(name, sddl, true)
	if err != nil {
		_ = windows.CloseHandle(closeEvent)
		return nil, err
	}
	return &pipeListener{
		name:       name,
		handle:     handle,
		closeEvent: closeEvent,
		sddl:       sddl,
	}, nil
}

// createPipeInstance makes one pipe instance with the given ACL.
func createPipeInstance(name, sddl string, firstInstance bool) (windows.Handle, error) {
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("service: parse pipe ACL: %w", err)
	}
	attributes := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}

	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("service: pipe name: %w", err)
	}

	openMode := uint32(pipeAccessDuplex | windows.FILE_FLAG_OVERLAPPED)
	if firstInstance {
		openMode |= fileFlagFirstPipeInstance
	}
	mode := uint32(pipeTypeByte | pipeReadmodeByte | pipeWait | pipeRejectRemoteClients)

	handle, _, callErr := procCreatePipe.Call(
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(openMode),
		uintptr(mode),
		uintptr(pipeUnlimitedInstances),
		pipeBufferSize,
		pipeBufferSize,
		0,
		uintptr(unsafe.Pointer(attributes)),
	)
	if windows.Handle(handle) == windows.InvalidHandle {
		return windows.InvalidHandle, fmt.Errorf("service: create pipe %s: %w", name, callErr)
	}
	return windows.Handle(handle), nil
}

// Accept waits for a client, then makes a fresh instance ready for the next one.
func (l *pipeListener) Accept() (Conn, error) {
	l.mu.Lock()
	if l.closed || l.handle == windows.InvalidHandle || l.handle == 0 || l.closeEvent == 0 {
		l.mu.Unlock()
		return nil, io.EOF
	}
	// Accept owns the current handle while blocked in ConnectNamedPipe so Close never
	// double-closes or cancels a stale handle.
	handle := l.handle
	l.handle = windows.InvalidHandle
	closeEv := l.closeEvent
	l.accepting++
	l.mu.Unlock()

	err := connectNamedPipe(handle, closeEv)

	l.mu.Lock()
	l.accepting--
	closing := l.closed
	if closing && l.accepting == 0 && l.closeEvent != 0 {
		_ = windows.CloseHandle(l.closeEvent)
		l.closeEvent = 0
	}
	l.mu.Unlock()

	if err != nil {
		_ = windows.CloseHandle(handle)
		if closing || errors.Is(err, io.EOF) || errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			return nil, io.EOF
		}
		return nil, err
	}

	// Close may have happened while this accept was completing.
	if closing {
		_ = windows.CloseHandle(handle)
		return nil, io.EOF
	}

	// The handle now belongs to this connection; the next one needs a new instance.
	next, err := createPipeInstance(l.name, l.sddl, false)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = windows.CloseHandle(next)
		_ = windows.CloseHandle(handle)
		return nil, io.EOF
	}
	l.handle = next
	l.mu.Unlock()
	return &pipeConn{handle: handle}, nil
}

// connectNamedPipe waits for a client on an overlapped pipe instance or closeEvent.
func connectNamedPipe(handle, closeEvent windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)

	var ov windows.Overlapped
	ov.HEvent = event
	result, _, callErr := procConnectPipe.Call(uintptr(handle), uintptr(unsafe.Pointer(&ov)))
	if result != 0 {
		return nil
	}
	if errors.Is(callErr, windows.ERROR_PIPE_CONNECTED) || errors.Is(callErr, windows.ERROR_NO_DATA) {
		return nil
	}
	if !errors.Is(callErr, windows.ERROR_IO_PENDING) {
		return callErr
	}
	handles := []windows.Handle{event, closeEvent}
	res, waitErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
	if res != windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(handle, &ov)
		var unused uint32
		_ = windows.GetOverlappedResult(handle, &ov, &unused, true)
		if res == windows.WAIT_OBJECT_0+1 {
			return io.EOF
		}
		if waitErr != nil {
			return waitErr
		}
		return io.EOF
	}
	var unused uint32
	if err := windows.GetOverlappedResult(handle, &ov, &unused, true); err != nil {
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) || errors.Is(err, windows.ERROR_NO_DATA) {
			return nil
		}
		return err
	}
	return nil
}

// Close stops accepting and signals any pending Accept to cancel cleanly.
func (l *pipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	handle := l.handle
	l.handle = windows.InvalidHandle
	if l.closeEvent != 0 {
		_ = windows.SetEvent(l.closeEvent)
		if l.accepting == 0 {
			_ = windows.CloseHandle(l.closeEvent)
			l.closeEvent = 0
		}
	}
	l.mu.Unlock()

	if handle != windows.InvalidHandle && handle != 0 {
		if err := windows.CloseHandle(handle); err != nil {
			return fmt.Errorf("service: close pipe: %w", err)
		}
	}
	return nil
}

// pipeConn is one accepted connection.
type pipeConn struct {
	handle   windows.Handle
	mu       sync.Mutex
	deadline time.Time
}

// ClientPID returns the connected client's Windows process ID via GetNamedPipeClientProcessId.
func (c *pipeConn) ClientPID() (uint32, error) {
	c.mu.Lock()
	h := c.handle
	c.mu.Unlock()
	if h == windows.InvalidHandle || h == 0 {
		return 0, os.ErrClosed
	}
	var pid uint32
	r, _, callErr := procGetPipeClientProcID.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	if r == 0 {
		return 0, callErr
	}
	return pid, nil
}

func (c *pipeConn) currentDeadline() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deadline
}

// SetDeadline bounds subsequent read/write operations on this pipe connection.
func (c *pipeConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.deadline = t
	c.mu.Unlock()
	return nil
}

// Read reads from the pipe with overlapped I/O and honours SetDeadline.
func (c *pipeConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := c.overlappedIO(true, p)
	return n, mapPipeReadErr(err)
}

// Write writes to the pipe with overlapped I/O and honours SetDeadline.
func (c *pipeConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := c.overlappedIO(false, p)
	return n, mapPipeWriteErr(err)
}

func (c *pipeConn) overlappedIO(isRead bool, p []byte) (int, error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)

	var ov windows.Overlapped
	ov.HEvent = event
	var immediate uint32
	if isRead {
		err = windows.ReadFile(c.handle, p, &immediate, &ov)
	} else {
		err = windows.WriteFile(c.handle, p, &immediate, &ov)
	}
	if err == nil {
		var n uint32
		if gErr := windows.GetOverlappedResult(c.handle, &ov, &n, false); gErr == nil {
			return int(n), nil
		}
		return int(immediate), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}

	waitMs := uint32(windows.INFINITE)
	if dl := c.currentDeadline(); !dl.IsZero() {
		rem := time.Until(dl)
		if rem <= 0 {
			waitMs = 0
		} else {
			waitMs = uint32(rem.Milliseconds())
		}
	}

	res, waitErr := windows.WaitForSingleObject(event, waitMs)
	if res == windows.WAIT_OBJECT_0 {
		var n uint32
		gErr := windows.GetOverlappedResult(c.handle, &ov, &n, true)
		return int(n), gErr
	}

	// Cancel before returning so the kernel never writes to stack-allocated ov afterwards.
	_ = windows.CancelIoEx(c.handle, &ov)
	var n uint32
	gErr := windows.GetOverlappedResult(c.handle, &ov, &n, true)
	if gErr == nil && n > 0 {
		return int(n), nil
	}
	if res == uint32(windows.WAIT_TIMEOUT) {
		return int(n), os.ErrDeadlineExceeded
	}
	if waitErr != nil {
		return int(n), waitErr
	}
	return int(n), gErr
}

func mapPipeReadErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) {
		return os.ErrClosed
	}
	return err
}

func mapPipeWriteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_NO_DATA) {
		return os.ErrClosed
	}
	return err
}

// Close closes the connection and disconnects the instance.
func (c *pipeConn) Close() error {
	if c.handle == windows.InvalidHandle || c.handle == 0 {
		return nil
	}
	// Disconnect first so the client sees an orderly end rather than a broken pipe.
	_, _, _ = procDisconnectEx.Call(uintptr(c.handle))
	err := windows.CloseHandle(c.handle)
	c.handle = windows.InvalidHandle
	return err
}

// Dial connects to the service's pipe.
//
// WaitNamedPipe is used first so a client that arrives while the service is busy gets a
// bounded wait rather than an immediate "pipe busy" error.
func Dial(name string, timeout time.Duration) (Conn, error) {
	if name == "" {
		name = DefaultPipeName
	}
	if timeout <= 0 {
		timeout = pipeConnectTimeout
	}

	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("service: pipe name: %w", err)
	}

	waited, _, waitErr := procWaitNamed.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(timeout.Milliseconds()))
	if waited == 0 {
		if errors.Is(waitErr, windows.ERROR_FILE_NOT_FOUND) || errors.Is(waitErr, syscall.ERROR_FILE_NOT_FOUND) {
			return nil, ErrNoService
		}
		return nil, fmt.Errorf("service: wait for pipe %s: %w", name, waitErr)
	}

	handle, err := windows.CreateFile(
		namePtr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil, ErrNoService
		}
		return nil, fmt.Errorf("service: open pipe %s: %w", name, err)
	}

	// Byte mode, so a message is read as written: a message-mode pipe would split a
	// JSON line that exceeded the buffer, and this protocol is line-based.
	mode := uint32(pipeReadmodeByte)
	if err := windows.SetNamedPipeHandleState(handle, &mode, nil, nil); err != nil {
		// Not fatal: the server side already set byte mode, and the client's copy
		// affects only how the client reads.
		_ = err
	}

	return &pipeConn{handle: handle}, nil
}

// processWatcher holds a handle to the caller's process so its exit can be seen.
type processWatcher struct{}

// newProcessWatcher returns the Windows process watcher.
func newProcessWatcher() CallerWatcher { return processWatcher{} }

// WatchExit waits for a process to end, in a goroutine, and closes the channel.
//
// SYNCHRONIZE plus WaitForSingleObject is the cheapest way to be told: it registers no
// callback, needs no message loop, and the handle is closed by this function's owner.
func (processWatcher) WatchExit(pid uint32) (<-chan struct{}, error) {
	if pid == 0 {
		return nil, errors.New("service: no caller pid")
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		// The caller is already gone. Returning a closed channel says exactly that, and
		// the supervisor stops the engine it was asked to start.
		exited := make(chan struct{})
		close(exited)
		return exited, nil
	}

	exited := make(chan struct{})
	go func() {
		defer close(exited)
		defer windows.CloseHandle(handle)
		// INFINITE: the wait ends when the process does, or never.
		_, _ = windows.WaitForSingleObject(handle, windows.INFINITE)
	}()
	return exited, nil
}
