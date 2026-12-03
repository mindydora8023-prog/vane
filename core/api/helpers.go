package api

// small shared helpers.

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// shortToken is a short, stable id derived from a string. A provider re-added with
// the same source gets the same id, so adding it twice is a change rather than a
// duplicate row.
func shortToken(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}

// nowTime is the clock, in one place.
func nowTime() time.Time { return time.Now() }

// reloadAfterChange asks the app to recompile, for a change that alters the config.
func (s *Server) reloadAfterChange() error {
	return s.app.Reload()
}
