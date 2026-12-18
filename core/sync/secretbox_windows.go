//go:build windows

package sync

import (
	"bytes"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// cryptProtectUIForbidden guarantees headless services/CLIs never block on a UI prompt.
	cryptProtectUIForbidden = 0x1
	// cryptProtectLocalMachine seals with the computer's DPAPI master key instead
	// of the calling user's key. VaneServiceV2 runs as LocalSystem while the
	// desktop and user-mode daemon run as the interactive user; both must be able
	// to open the same device-local credentials.
	cryptProtectLocalMachine = 0x4
)

// dpapiMachinePrefix identifies blobs sealed with the machine-scoped key.
// Legacy blobs are bare user-scoped DPAPI ciphertext and remain readable so
// they can be transparently re-sealed on first successful open.
var dpapiMachinePrefix = []byte("VNDPAPI2\x00")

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
	blob, err := callDPAPI(procCryptProtectData, plain, cryptProtectUIForbidden|cryptProtectLocalMachine)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(dpapiMachinePrefix)+len(blob))
	out = append(out, dpapiMachinePrefix...)
	out = append(out, blob...)
	return out, nil
}

func (dpapiSecretBox) Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("sync: cannot open empty secret")
	}
	if bytes.HasPrefix(sealed, dpapiMachinePrefix) {
		payload := sealed[len(dpapiMachinePrefix):]
		if len(payload) == 0 {
			return nil, errors.New("sync: empty machine-scoped DPAPI ciphertext")
		}
		return callDPAPI(procCryptUnprotectData, payload, cryptProtectUIForbidden|cryptProtectLocalMachine)
	}
	// Legacy format: sealed under the current interactive user's DPAPI key.
	return callDPAPI(procCryptUnprotectData, sealed, cryptProtectUIForbidden)
}

// UsesLegacyScope reports whether sealed predates machine-scoped sealing.
func (dpapiSecretBox) UsesLegacyScope(sealed []byte) bool {
	return len(sealed) > 0 && !bytes.HasPrefix(sealed, dpapiMachinePrefix)
}

func callDPAPI(proc *windows.LazyProc, input []byte, flags uintptr) ([]byte, error) {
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
		flags,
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
