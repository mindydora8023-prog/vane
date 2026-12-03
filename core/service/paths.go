package service

// Path validation for an install, kept portable so its tests run everywhere.

import (
	"errors"
	"path/filepath"
	"strings"
)

var (
	errEmptyInstallPath    = errors.New("service: no service executable path")
	errRelativeInstallPath = errors.New("service: the service executable path must be absolute")
	errNotExecutable       = errors.New("service: the service executable must be a .exe")
)

// isAbsPath reports whether a path is absolute by Go's own rules.
func isAbsPath(path string) bool { return filepath.IsAbs(path) }

// extOf returns a path's extension, lower-cased.
func extOf(path string) string { return strings.ToLower(filepath.Ext(path)) }
