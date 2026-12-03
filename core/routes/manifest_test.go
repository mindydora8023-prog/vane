package routes

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// readManifest reads resources/manifest.json, the lockfile fetch-core.ps1
// writes, and returns the set of file names it records.
//
// The catalog is checked against it so a service cannot name a rule data file
// that was never downloaded, and the asset list cannot drift from what the
// catalog uses. A missing manifest is a skip rather than a failure: the
// downloaded data is not in version control.
func readManifest(t *testing.T) map[string]bool {
	t.Helper()
	path := filepath.Join("..", "..", "resources", "manifest.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("no manifest at %s; run scripts/fetch-core.ps1", path)
	}
	var doc struct {
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	// PowerShell writes UTF-8 with a BOM by default, which encoding/json
	// refuses. Strip it rather than make the script's output unusable.
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("manifest is not readable JSON: %v", err)
	}
	out := make(map[string]bool, len(doc.Files))
	for _, f := range doc.Files {
		out[f.Name] = true
	}
	if len(out) == 0 {
		t.Fatal("manifest lists no files")
	}
	return out
}
