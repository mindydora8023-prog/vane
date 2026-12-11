//go:build windows

package ipc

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
	pipeAccessDuplex          = 0x00000003 // PIPE_ACCESS_DUPLEX
	pipeTypeByte              = 0x00000000 // PIPE_TYPE_BYTE
	pipeReadmodeByte          = 0x00000000 // PIPE_READMODE_BYTE
	pipeWait                  = 0x00000000 // PIPE_WAIT
	pipeRejectRemoteClients   = 0x00000008 // PIPE_REJECT_REMOTE_CLIENTS
	pipeUnlimitedInstances    = 255        // PIPE_UNLIMITED_INSTANCES
	fileFlagFirstPipeInstance = 0x00080000 // FILE_FLAG_FIRST_PIPE_INSTANCE

	pipeBufferSize     = 64 << 10
	defaultDialTimeout = 5 * time.Second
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

type pipeListener struct {
	name       string
	sddl       string
	mu         sync.Mutex
	handle     windows.Handle
	closeEvent windows.Handle
	accepting  int
	closed     bool
}

// ListenPipe creates a Windows Named Pipe protected by sddl and bound with
// FILE_FLAG_FIRST_PIPE_INSTANCE + PIPE_REJECT_REMOTE_CLIENTS so no pre-squatted
// local process or remote SMB client can hijack or reach the daemon pipe.
func ListenPipe(name, sddl string) (net.Listener, error) {
	if name == "" {
		return nil, errors.New("ipc: pipe name is required")
	}
	if sddl == "" {
		return nil, errors.New("ipc: pipe SDDL security descriptor is required")
	}

	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("ipc: create listener close event: %w", err)
	}
	handle, err := createPipeInstance(name, sddl, true)
	if err != nil {
		_ = windows.CloseHandle(closeEv)
		return nil, err
	}
	return &pipeListener{
		name:       name,
		sddl:       sddl,
		handle:     handle,
		closeEvent: closeEv,
	}, nil
}

func createPipeInstance(name, sddl string, firstInstance bool) (windows.Handle, error) {
	descriptor, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("ipc: parse pipe SDDL: %w", err)
	}
	attrs := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("ipc: encode pipe name: %w", err)
	}

	openMode := uint32(pipeAccessDuplex | windows.FILE_FLAG_OVERLAPPED)
	if firstInstance {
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
		uintptr(unsafe.Pointer(attrs)),
	)
	if windows.Handle(rawHandle) == windows.InvalidHandle {
		return windows.InvalidHandle, fmt.Errorf("ipc: create pipe %s: %w", name, callErr)
	}
	return windows.Handle(rawHandle), nil
}

func (l *pipeListener) Addr() net.Addr {
	return pipeAddr(l.name)
}

func (l *pipeListener) Accept() (net.Conn, error) {
	for {
		l.mu.Lock()
		if l.closed || l.handle == windows.InvalidHandle || l.handle == 0 || l.closeEvent == 0 {
			l.mu.Unlock()
			return nil, net.ErrClosed
		}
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
			if closing {
				return nil, net.ErrClosed
			}
			// Transient disconnect before handshake completed: allocate a fresh listening instance.
			if errors.Is(err, windows.ERROR_NO_DATA) || errors.Is(err, windows.ERROR_BROKEN_PIPE) {
				next, nerr := createPipeInstance(l.name, l.sddl, false)
				if nerr != nil {
					return nil, nerr
				}
				l.mu.Lock()
				if l.closed {
					l.mu.Unlock()
					_ = windows.CloseHandle(next)
					return nil, net.ErrClosed
				}
				l.handle = next
				l.mu.Unlock()
				continue
			}
			return nil, err
		}

		if closing {
			_ = windows.CloseHandle(handle)
			return nil, net.ErrClosed
		}

		next, err := createPipeInstance(l.name, l.sddl, false)
		if err != nil {
			_ = windows.CloseHandle(handle)
			return nil, err
		}

		connCloseEv, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			_ = windows.CloseHandle(next)
			_ = windows.CloseHandle(handle)
			return nil, fmt.Errorf("ipc: create conn close event: %w", err)
		}

		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			_ = windows.CloseHandle(connCloseEv)
			_ = windows.CloseHandle(next)
			_ = windows.CloseHandle(handle)
			return nil, net.ErrClosed
		}
		l.handle = next
		l.mu.Unlock()

		return newPipeConn(l.name, handle, connCloseEv, true), nil
	}
}

func connectNamedPipe(handle, closeEvent windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)

	var ov windows.Overlapped
	ov.HEvent = event
	res, _, callErr := procConnectPipe.Call(uintptr(handle), uintptr(unsafe.Pointer(&ov)))
	if res != 0 {
		return nil
	}
	if errors.Is(callErr, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(callErr, windows.ERROR_IO_PENDING) {
		return callErr
	}

	handles := []windows.Handle{event, closeEvent}
	waitRes, waitErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
	if waitRes != windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(handle, &ov)
		var unused uint32
		_ = windows.GetOverlappedResult(handle, &ov, &unused, true)
		if waitRes == windows.WAIT_OBJECT_0+1 {
			return net.ErrClosed
		}
		if waitErr != nil {
			return waitErr
		}
		return net.ErrClosed
	}

	var unused uint32
	if err := windows.GetOverlappedResult(handle, &ov, &unused, true); err != nil {
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			return nil
		}
		return err
	}
	return nil
}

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
		_ = windows.CloseHandle(handle)
	}
	return nil
}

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

	// Cancel before stack frame returns so the kernel never writes to stack-allocated ov.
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

// DialPipe connects to an active Windows Named Pipe server, retrying boundedly
// across ERROR_PIPE_BUSY bursts while respecting ctx cancellation.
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
