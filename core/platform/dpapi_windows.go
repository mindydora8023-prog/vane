//go:build windows

package platform

// DPAPI, through crypt32.
//
// The two calls are the whole of it. What is worth stating is the flags and the
// ownership: CRYPTPROTECT_UI_FORBIDDEN is why a headless run cannot hang on a prompt it
// will never show, and the output blob is freed with LocalFree because it is the one
// allocation in this program that is not Go's.

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// cryptProtectUIForbidden fails the call rather than showing a prompt.
//
// A prompt is what DPAPI offers when it needs the user to confirm - for example when a
// different account tries to open the data. Vane runs without a window often enough that
// a blocking dialog would be a hang, so the call is told to fail instead.
const cryptProtectUIForbidden = 0x1

var (
	crypt32DLL           = windows.NewLazySystemDLL("crypt32.dll")
	kernel32DLL          = windows.NewLazySystemDLL("kernel32.dll")
	procCryptProtectData = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotect   = crypt32DLL.NewProc("CryptUnprotectData")
	procLocalFree        = kernel32DLL.NewProc("LocalFree")
)

// dataBlob is the DATA_BLOB structure.
//
// The pointer is a *byte rather than a uintptr. A uintptr stored in a struct is the one
// shape the garbage collector cannot follow and `go vet` refuses to accept: it may point
// at memory that has already moved. Keeping it typed means the buffer stays alive for as
// long as the blob does, and the cast to uintptr happens at the call, where it is allowed.
type dataBlob struct {
	Size uint32
	Data *byte
}

// windowsSecretBox is the real implementation.
type windowsSecretBox struct{}

// defaultSecretBox returns the Windows box.
func defaultSecretBox() SecretBox { return windowsSecretBox{} }

// Describe names the mechanism.
func (windowsSecretBox) Describe() string { return "dpapi" }

// Protect encrypts plain for this account on this machine.
func (windowsSecretBox) Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		// Encrypting nothing produces a blob that decrypts to nothing, which is
		// indistinguishable from a failed read later. Refusing is clearer.
		return nil, fmt.Errorf("platform: nothing to protect")
	}
	return cryptData(procCryptProtectData, plain)
}

// Unprotect reverses Protect.
func (windowsSecretBox) Unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, fmt.Errorf("platform: nothing to unprotect")
	}
	return cryptData(procCryptUnprotect, cipher)
}

// cryptData calls CryptProtectData or CryptUnprotectData.
func cryptData(proc *windows.LazyProc, input []byte) ([]byte, error) {
	in := dataBlob{
		Size: uint32(len(input)),
		Data: &input[0],
	}
	var out dataBlob

	// The description and the entropy are both nil: there is one secret per file and
	// nothing to disambiguate, and adding entropy that is stored beside the ciphertext
	// would not add anything an attacker could not reproduce.
	ret, _, err := proc.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // pszDataDescr
		0, // pOptionalEntropy
		0, // pvReserved
		0, // pPromptStruct
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if ret == 0 {
		return nil, fmt.Errorf("platform: %s: %w", proc.Name, err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))

	// Copy before freeing: out.Data is the one allocation Go does not own.
	result := make([]byte, out.Size)
	copy(result, unsafe.Slice(out.Data, out.Size))
	return result, nil
}
