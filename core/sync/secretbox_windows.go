//go:build windows

package sync

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// cryptProtectUIForbidden guarantees headless services/CLIs never block on a UI prompt.
const cryptProtectUIForbidden = 0x1

var (
	crypt32DLL             = windows.NewLazySystemDLL("crypt32.dll")
	kernel32DLL            = windows.NewLazySystemDLL("kernel32.dll")
	procCryptProtectData   = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32DLL.NewProc("CryptUnprotectData")
	procLocalFree          = kernel32DLL.NewProc("LocalFree")
)

// dpapiBlob matches Windows DATA_BLOB using a typed *byte pointer so Go's GC
// pins the backing slice across syscall boundaries and satisfies go vet.
type dpapiBlob struct {
	Size uint32
	Data *byte
}

type dpapiSecretBox struct{}

func newPlatformSecretBox() SecretBox {
	return dpapiSecretBox{}
}

// NewDPAPISecretBox returns a Windows DPAPI SecretBox backed by CryptProtectData
// and CryptUnprotectData with CRYPTPROTECT_UI_FORBIDDEN.
func NewDPAPISecretBox() SecretBox {
	return dpapiSecretBox{}
}

func (dpapiSecretBox) Seal(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("sync: cannot seal empty secret")
	}
	return callDPAPI(procCryptProtectData, plain)
}

func (dpapiSecretBox) Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("sync: cannot open empty secret")
	}
	return callDPAPI(procCryptUnprotectData, sealed)
}

func callDPAPI(proc *windows.LazyProc, input []byte) ([]byte, error) {
	in := dpapiBlob{
		Size: uint32(len(input)),
		Data: &input[0],
	}
	var out dpapiBlob

	ret, _, callErr := proc.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // pszDataDescr
		0, // pOptionalEntropy
		0, // pvReserved
		0, // pPromptStruct
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if ret == 0 {
		return nil, fmt.Errorf("sync: %s: %w", proc.Name, callErr)
	}
	if out.Data != nil {
		defer procLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	}
	if out.Size == 0 || out.Data == nil {
		return []byte{}, nil
	}

	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}
