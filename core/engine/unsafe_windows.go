//go:build windows

package engine

import "unsafe"

// Two tiny helpers so the job-object call reads the way the Windows API is
// documented, without pulling unsafe into the middle of the driver.
//
// The pointer must be to the caller's own value, not to a copy: taking the
// address of an interface parameter gives a pointer to a boxed copy of unknown
// layout, which is how SetInformationJobObject ends up answering
// ERROR_BAD_LENGTH.

// unsafePointer returns the address of v as the uintptr the syscall expects.
func unsafePointer[T any](v *T) uintptr { return uintptr(unsafe.Pointer(v)) }

// unsafeSizeof returns the size of a T in bytes.
func unsafeSizeof[T any](v *T) uintptr { return unsafe.Sizeof(*v) }
