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
	modkernel32      = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePipe   = modkernel32.NewProc("CreateNamedPipeW")
	procConnectPipe  = modkernel32.NewProc("ConnectNamedPipe")
	procWaitNamed    = modkernel32.NewProc("WaitNamedPipeW")
	procDisconnectEx = modkernel32.NewProc("DisconnectNamedPipe")
)

// pipeListener accepts connections on one named pipe.
type pipeListener struct {
	name string
	// handle is the listening instance, replaced after each accept.
	handle windows.Handle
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

	listener := &pipeListener{name: name, sddl: sddl}
	handle, err := createPipeInstance(name, sddl, true)
	if err != nil {
		return nil, err
	}
	listener.handle = handle
	return listener, nil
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

	openMode := uint32(pipeAccessDuplex)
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
	if l.closed {
		l.mu.Unlock()
		return nil, io.EOF
	}
	handle := l.handle
	l.mu.Unlock()

	// A blocking connect on the listening instance.
	if err := connectNamedPipe(handle); err != nil {
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			return nil, io.EOF
		}
		return nil, err
	}

	// Close may have happened while this accept was blocked. Reporting EOF here is what
	// lets the caller's accept loop exit instead of looping on a dead listener.
	l.mu.Lock()
	closing := l.closed
	l.mu.Unlock()
	if closing {
		_ = windows.CloseHandle(handle)
		return nil, io.EOF
	}

	// The handle now belongs to this connection; the next one needs a new instance.
	if next, err := createPipeInstance(l.name, l.sddl, false); err == nil {
		l.mu.Lock()
		l.handle = next
		l.mu.Unlock()
	}
	return &pipeConn{handle: handle}, nil
}

// connectNamedPipe waits for a client on an instance.
func connectNamedPipe(handle windows.Handle) error {
	result, _, callErr := procConnectPipe.Call(uintptr(handle), 0, 0, 0)
	if result != 0 {
		return nil
	}
	// ERROR_PIPE_CONNECTED (535) means a client connected in the window between create
	// and connect, which is success. ERROR_IO_PENDING is not expected on a blocking
	// handle, but a spurious one is not a reason to fail: the client is there.
	if errors.Is(callErr, windows.ERROR_PIPE_CONNECTED) || errors.Is(callErr, windows.ERROR_IO_PENDING) {
		return nil
	}
	// ERROR_NO_DATA means the client connected and left before we got here; the next
	// accept will find a new one.
	if errors.Is(callErr, windows.ERROR_NO_DATA) {
		return nil
	}
	return callErr
}

// Close stops accepting and closes the listening instance.
//
// A blocked ConnectNamedPipe cannot be interrupted through the handle it is waiting on -
// CancelIoEx does not abort a synchronous wait - so the accept is woken by connecting to
// the pipe once and closing that connection immediately. Accept then sees `closed` and
// returns EOF. Without this, a test that closes a listener would hang until its process
// exited.
func (l *pipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	handle := l.handle
	l.mu.Unlock()

	// Wake the pending accept.
	if namePtr, err := windows.UTF16PtrFromString(l.name); err == nil {
		woke, _, _ := procWaitNamed.Call(uintptr(unsafe.Pointer(namePtr)), 50)
		if woke != 0 {
			if woken, err := windows.CreateFile(
				namePtr,
				windows.GENERIC_READ|windows.GENERIC_WRITE,
				0, nil, windows.OPEN_EXISTING, 0, 0,
			); err == nil {
				_ = windows.CloseHandle(woken)
			}
		}
	}

	if handle == windows.InvalidHandle || handle == 0 {
		return nil
	}
	err := windows.CloseHandle(handle)
	if err != nil {
		return fmt.Errorf("service: close pipe: %w", err)
	}
	return nil
}

// pipeConn is one accepted connection.
type pipeConn struct {
	handle windows.Handle
}

// Read reads from the pipe.
func (c *pipeConn) Read(p []byte) (int, error) {
	var read uint32
	if err := windows.ReadFile(c.handle, p, &read, nil); err != nil {
		// ERROR_BROKEN_PIPE and ERROR_PIPE_NOT_CONNECTED both mean the client left.
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) {
			return int(read), os.ErrClosed
		}
		return int(read), err
	}
	return int(read), nil
}

// Write writes to the pipe.
func (c *pipeConn) Write(p []byte) (int, error) {
	var wrote uint32
	if err := windows.WriteFile(c.handle, p, &wrote, nil); err != nil {
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_NO_DATA) {
			return int(wrote), os.ErrClosed
		}
		return int(wrote), err
	}
	return int(wrote), nil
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

// SetDeadline is a no-op on a named pipe.
//
// A pipe has no SetDeadline; the equivalent needs overlapped IO, and every read and
// write here is to a local service that answers promptly. Reporting success rather than
// an error keeps the shared read loop free of a platform branch, and the loop's own
// timeout is what actually bounds a hung client.
func (c *pipeConn) SetDeadline(time.Time) error { return nil }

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
		0,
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
