package service

// Small pieces the rest of the package leans on.
//
// They are here rather than in protocol.go because they are about buffering and the
// process's own identity, not about the wire format.

import (
	"bufio"
	"io"
	"os"
)

// newReader wraps a connection in the buffered reader the line protocol expects.
func newReader(conn io.Reader) *bufio.Reader {
	return bufio.NewReaderSize(conn, 64<<10)
}

// osGetpid reports this process's id, without a platform file.
func osGetpid() int { return os.Getpid() }
