//go:build windows

package ipcclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pipeAccessDuplex          = 0x00000003
	pipeTypeByte              = 0x00000000
	pipeReadmodeByte          = 0x00000000
	pipeWait                  = 0x00000000
	pipeRejectRemoteClients   = 0x00000008
	pipeUnlimitedInstances    = 255
	fileFlagFirstPipeInstance = 0x00080000
	pipeBufferSize            = 64 << 10
	defaultDialTimeout        = 3 * time.Second
)

var (
	modkernel32      = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePipe   = modkernel32.NewProc("CreateNamedPipeW")
	procConnectPipe  = modkernel32.NewProc("ConnectNamedPipe")
	procWaitNamed    = modkernel32.NewProc("WaitNamedPipeW")
	procDisconnectEx = modkernel32.NewProc("DisconnectNamedPipe")
)

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

type pipeConn struct {
	name          string
	isServer      bool
	mu            sync.Mutex
	handle        windows.Handle
	closeEvent    windows.Handle
	activeIO      int
	closed        bool
	readDeadline  time.Time
	writeDeadline time.Time
}

func newPipeConn(name string, handle, closeEv windows.Handle, isServer bool) *pipeConn {
	return &pipeConn{
		name:       name,
		isServer:   isServer,
		handle:     handle,
		closeEvent: closeEv,
	}
}

func (c *pipeConn) LocalAddr() net.Addr  { return pipeAddr(c.name) }
func (c *pipeConn) RemoteAddr() net.Addr { return pipeAddr(c.name) }

func (c *pipeConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDeadline = t
	c.writeDeadline = t
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDeadline = t
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.writeDeadline = t
	c.mu.Unlock()
	return nil
}

func (c *pipeConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *pipeConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := c.overlappedIO(true, p)
	if err == nil {
		return n, nil
	}
	if c.isClosed() {
		return n, net.ErrClosed
	}
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
		errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
		errors.Is(err, windows.ERROR_NO_DATA) {
		return n, io.EOF
	}
	return n, err
}

func (c *pipeConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n, err := c.overlappedIO(false, p)
	if err == nil {
		return n, nil
	}
	if c.isClosed() {
		return n, net.ErrClosed
	}
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
		errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
		errors.Is(err, windows.ERROR_NO_DATA) {
		return n, net.ErrClosed
	}
	return n, err
}

func (c *pipeConn) overlappedIO(isRead bool, p []byte) (int, error) {
	c.mu.Lock()
	if c.closed || c.handle == windows.InvalidHandle || c.handle == 0 {
		c.mu.Unlock()
		return 0, net.ErrClosed
	}
	handle := c.handle
	closeEv := c.closeEvent
	var dl time.Time
	if isRead {
		dl = c.readDeadline
	} else {
		dl = c.writeDeadline
	}
	c.activeIO++
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		c.activeIO--
		shouldRelease := c.closed && c.activeIO == 0
		h := c.handle
		ev := c.closeEvent
		if shouldRelease {
			c.handle = windows.InvalidHandle
			c.closeEvent = 0
		}
		c.mu.Unlock()
		if shouldRelease {
			c.releaseHandles(h, ev)
		}
	}()

	if !dl.IsZero() && !time.Now().Before(dl) {
		return 0, os.ErrDeadlineExceeded
	}

	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)

	var ov windows.Overlapped
	ov.HEvent = event
	var immediate uint32
	if isRead {
		err = windows.ReadFile(handle, p, &immediate, &ov)
	} else {
		err = windows.WriteFile(handle, p, &immediate, &ov)
	}
	if err == nil {
		var n uint32
		if gErr := windows.GetOverlappedResult(handle, &ov, &n, false); gErr == nil {
			return int(n), nil
		}
		return int(immediate), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}

	waitMs := uint32(windows.INFINITE)
	if !dl.IsZero() {
		rem := time.Until(dl)
		if rem <= 0 {
			waitMs = 0
		} else {
			waitMs = uint32(rem.Milliseconds())
		}
	}

	handles := []windows.Handle{event, closeEv}
	res, waitErr := windows.WaitForMultipleObjects(handles, false, waitMs)
	if res == windows.WAIT_OBJECT_0 {
		var n uint32
		gErr := windows.GetOverlappedResult(handle, &ov, &n, true)
		return int(n), gErr
	}

	_ = windows.CancelIoEx(handle, &ov)
	var n uint32
	gErr := windows.GetOverlappedResult(handle, &ov, &n, true)
	if gErr == nil && n > 0 {
		return int(n), nil
	}
	if res == windows.WAIT_OBJECT_0+1 {
		return int(n), net.ErrClosed
	}
	if res == uint32(windows.WAIT_TIMEOUT) {
		return int(n), os.ErrDeadlineExceeded
	}
	if waitErr != nil {
		return int(n), waitErr
	}
	return int(n), gErr
}

func (c *pipeConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	if c.closeEvent != 0 {
		_ = windows.SetEvent(c.closeEvent)
	}
	shouldRelease := c.activeIO == 0
	h := c.handle
	ev := c.closeEvent
	if shouldRelease {
		c.handle = windows.InvalidHandle
		c.closeEvent = 0
	}
	c.mu.Unlock()

	if shouldRelease {
		c.releaseHandles(h, ev)
	}
	return nil
}

func (c *pipeConn) releaseHandles(h, ev windows.Handle) {
	if h != windows.InvalidHandle && h != 0 {
		if c.isServer {
			_, _, _ = procDisconnectEx.Call(uintptr(h))
		}
		_ = windows.CloseHandle(h)
	}
	if ev != 0 {
		_ = windows.CloseHandle(ev)
	}
}

// DialPipe connects to a Windows Named Pipe with bounded busy-retry and context cancellation.
func DialPipe(ctx context.Context, name string, timeout time.Duration) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if name == "" {
		return nil, errors.New("ipc: pipe name is required")
	}
	if timeout <= 0 {
		timeout = defaultDialTimeout
	}

	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, fmt.Errorf("ipc: encode pipe name: %w", err)
	}

	deadline := time.Now().Add(timeout)
	if ctxDL, ok := ctx.Deadline(); ok && ctxDL.Before(deadline) {
		deadline = ctxDL
	}

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		handle, openErr := windows.CreateFile(
			namePtr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED,
			0,
		)
		if openErr == nil {
			mode := uint32(pipeReadmodeByte)
			_ = windows.SetNamedPipeHandleState(handle, &mode, nil, nil)
			closeEv, evErr := windows.CreateEvent(nil, 1, 0, nil)
			if evErr != nil {
				_ = windows.CloseHandle(handle)
				return nil, fmt.Errorf("ipc: create client pipe event: %w", evErr)
			}
			return newPipeConn(name, handle, closeEv, false), nil
		}

		if errors.Is(openErr, windows.ERROR_FILE_NOT_FOUND) || errors.Is(openErr, syscall.ERROR_FILE_NOT_FOUND) {
			return nil, fmt.Errorf("%w (%s)", ErrDaemonUnavailable, name)
		}
		if !errors.Is(openErr, windows.ERROR_PIPE_BUSY) {
			return nil, fmt.Errorf("ipc: open pipe %s: %w", name, openErr)
		}

		rem := time.Until(deadline)
		if rem <= 0 {
			return nil, fmt.Errorf("%w: pipe %s busy timeout", ErrDaemonUnavailable, name)
		}
		chunk := rem
		if chunk > 100*time.Millisecond {
			chunk = 100 * time.Millisecond
		}
		waitMs := uintptr(chunk.Milliseconds())
		if waitMs == 0 {
			waitMs = 1
		}
		waited, _, waitErr := procWaitNamed.Call(uintptr(unsafe.Pointer(namePtr)), waitMs)
		if waited == 0 && (errors.Is(waitErr, windows.ERROR_FILE_NOT_FOUND) || errors.Is(waitErr, syscall.ERROR_FILE_NOT_FOUND)) {
			return nil, fmt.Errorf("%w (%s)", ErrDaemonUnavailable, name)
		}
	}
}

// ListenLocalTestPipe creates a current-user Named Pipe listener strictly for unit tests.
func ListenLocalTestPipe(name string) (net.Listener, error) {
	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	h, err := createTestPipeInstance(name, true)
	if err != nil {
		_ = windows.CloseHandle(closeEv)
		return nil, err
	}
	return &testPipeListener{name: name, handle: h, closeEvent: closeEv}, nil
}

type testPipeListener struct {
	name       string
	mu         sync.Mutex
	handle     windows.Handle
	closeEvent windows.Handle
	closed     bool
}

func createTestPipeInstance(name string, first bool) (windows.Handle, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, err
	}
	openMode := uint32(pipeAccessDuplex | windows.FILE_FLAG_OVERLAPPED)
	if first {
		openMode |= fileFlagFirstPipeInstance
	}
	pipeMode := uint32(pipeTypeByte | pipeReadmodeByte | pipeWait | pipeRejectRemoteClients)
	rawHandle, _, callErr := procCreatePipe.Call(
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(openMode),
		uintptr(pipeMode),
		uintptr(pipeUnlimitedInstances),
		pipeBufferSize,
		pipeBufferSize,
		0,
		0,
	)
	if windows.Handle(rawHandle) == windows.InvalidHandle {
		return windows.InvalidHandle, callErr
	}
	return windows.Handle(rawHandle), nil
}

func (l *testPipeListener) Addr() net.Addr { return pipeAddr(l.name) }

func (l *testPipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.closed || l.handle == windows.InvalidHandle {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	h := l.handle
	l.handle = windows.InvalidHandle
	closeEv := l.closeEvent
	l.mu.Unlock()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	res, _, callErr := procConnectPipe.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)))
	if res == 0 && !errors.Is(callErr, windows.ERROR_PIPE_CONNECTED) {
		if !errors.Is(callErr, windows.ERROR_IO_PENDING) {
			_ = windows.CloseHandle(h)
			return nil, callErr
		}
		waitRes, _ := windows.WaitForMultipleObjects([]windows.Handle{ev, closeEv}, false, windows.INFINITE)
		if waitRes != windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(h, &ov)
			_ = windows.CloseHandle(h)
			return nil, net.ErrClosed
		}
	}

	next, err := createTestPipeInstance(l.name, false)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	connCloseEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(next)
		_ = windows.CloseHandle(h)
		return nil, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = windows.CloseHandle(connCloseEv)
		_ = windows.CloseHandle(next)
		_ = windows.CloseHandle(h)
		return nil, net.ErrClosed
	}
	l.handle = next
	l.mu.Unlock()
	return newPipeConn(l.name, h, connCloseEv, true), nil
}

func (l *testPipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	h := l.handle
	l.handle = windows.InvalidHandle
	if l.closeEvent != 0 {
		_ = windows.SetEvent(l.closeEvent)
	}
	l.mu.Unlock()
	if h != windows.InvalidHandle && h != 0 {
		_ = windows.CloseHandle(h)
	}
	return nil
}
