package service

// The trust boundary, in three functions.
//
// Each of these is small on purpose and each is a tripwire: they are the places where a
// wrong answer means "an unelevated process got an elevated program to run something it
// chose". That is why they are pure functions with tests rather than logic inlined into
// the pipe handler.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// EngineRelativePath is where the engine lives inside a portable install's directory.
//
// It is a constant, not a parameter: a caller supplies a config, and the program that
// reads it is chosen here. That is the whole point - if a path could come from the
// request, the SHA-256 check would be protecting a file the attacker also chooses.
//
// Forward slashes because this is a path fragment, not a platform path: on Linux a
// backslash is a legal filename character, so `resources\bin\mihomo.exe` would join into
// one component with that literal name and then fail the containment check. Callers
// convert with filepath.FromSlash to get the separator of the platform they are on.
const EngineRelativePath = "resources/bin/mihomo.exe"

// BuildInstallDirSDDL produces the security descriptor for the protected install folder.
//
// It is a protected DACL (D:P) so inherited permissions from ProgramData cannot widen it.
// Administrators and SYSTEM get full control; Builtin Users get read and execute, which
// is what a client needs to connect to the pipe and what the engine needs to load. There
// is deliberately no write ACE for anyone below administrator: the folder holds the
// executable the elevated service runs, so write access to it is equivalent to running
// code as SYSTEM.
func BuildInstallDirSDDL() string {
	// OICI: object and container inherit, so the files inside inherit this DACL.
	// GRGX: generic read and generic execute.
	return "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)(A;OICI;GRGX;;;BU)"
}

// BuildWorkDirSDDL produces the security descriptor for the service's own work directory.
//
// Unlike the install folder, Builtin Users get no access here: the work directory holds
// the engine's runtime config, staged providers, and logs written as SYSTEM.
func BuildWorkDirSDDL() string {
	return "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)"
}

// ServiceWorkDir resolves the service-owned work directory (<serviceDir>\work) and
// refuses if the target is a symlink or reparse point.
func ServiceWorkDir(serviceDir string) (string, error) {
	if strings.TrimSpace(serviceDir) == "" {
		return "", errors.New("service: no service directory")
	}
	root, err := filepath.Abs(filepath.Clean(serviceDir))
	if err != nil {
		return "", fmt.Errorf("service: resolve service directory: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	workDir := filepath.Join(realRoot, "work")
	if reparse, err := isReparsePoint(workDir); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("service: inspect work directory: %w", err)
		}
	} else if reparse {
		return "", errors.New("service: work directory must not be a symlink or reparse point")
	}
	if !isWithin(workDir, realRoot) {
		return "", errors.New("service: work directory escapes service directory")
	}
	return workDir, nil
}

// ValidateAssetSourceDir checks that a caller-supplied read-only asset source directory
// is an existing absolute directory free of symlinks/reparse points and outside
// forbidden or OS system roots.
func ValidateAssetSourceDir(candidate, forbiddenRoot string) (string, error) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" || !filepath.IsAbs(trimmed) {
		return "", errors.New("service: asset source directory must be an absolute path")
	}
	abs := filepath.Clean(trimmed)
	for cur := abs; ; {
		if reparse, err := isReparsePoint(cur); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("service: inspect asset source path: %w", err)
			}
		} else if reparse {
			return "", errors.New("service: asset source path contains a symlink or reparse point")
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("service: asset source directory: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("service: asset source path is not a directory")
	}
	realSrc, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("service: resolve asset source directory: %w", err)
	}
	if forbiddenRoot != "" {
		realForbidden, err := filepath.EvalSymlinks(forbiddenRoot)
		if err != nil {
			realForbidden, _ = filepath.Abs(filepath.Clean(forbiddenRoot))
		}
		if realForbidden != "" && (isWithin(realSrc, realForbidden) || isWithin(realForbidden, realSrc)) {
			return "", errors.New("service: asset source directory must not overlap service work directory")
		}
	}
	for _, envName := range []string{"SystemRoot", "WINDIR", "ProgramFiles", "ProgramFiles(x86)"} {
		sysDir := strings.TrimSpace(os.Getenv(envName))
		if sysDir == "" {
			continue
		}
		realSys, err := filepath.EvalSymlinks(sysDir)
		if err != nil {
			realSys, _ = filepath.Abs(filepath.Clean(sysDir))
		}
		if realSys != "" && isWithin(realSrc, realSys) {
			return "", errors.New("service: asset source directory must not point into a system directory")
		}
	}
	return realSrc, nil
}

// syncServiceAssets copies allowlisted read-only engine assets from srcDir into the
// service-owned dstWorkDir without following symlinks or reparse points.
func syncServiceAssets(srcDir, dstWorkDir string) error {
	if err := os.MkdirAll(dstWorkDir, 0o700); err != nil {
		return fmt.Errorf("service: create work dir: %w", err)
	}
	if reparse, err := isReparsePoint(dstWorkDir); err != nil {
		return fmt.Errorf("service: inspect work directory: %w", err)
	} else if reparse {
		return errors.New("service: work directory must not be a symlink or reparse point")
	}

	const (
		maxGeoIPBytes = 64 << 20
		maxAssetBytes = 32 << 20
	)
	srcGeo := filepath.Join(srcDir, "geoip.metadb")
	if _, err := os.Lstat(srcGeo); err == nil {
		if err := copyRegularFileBounded(srcGeo, filepath.Join(dstWorkDir, "geoip.metadb"), maxGeoIPBytes); err != nil {
			return err
		}
	}

	allowedExts := map[string]map[string]bool{
		"providers": {".yaml": true, ".yml": true, ".txt": true, ".list": true},
		"rules":     {".mrs": true},
		"rulesets":  {".yaml": true, ".yml": true, ".txt": true, ".list": true, ".mrs": true},
	}
	for _, sub := range []string{"providers", "rules", "rulesets"} {
		srcSub := filepath.Join(srcDir, sub)
		dstSub := filepath.Join(dstWorkDir, sub)

		srcInfo, statErr := os.Lstat(srcSub)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				if err := pruneAssetSubdir(dstSub, nil); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("service: inspect %s: %w", sub, statErr)
		}
		if reparse, err := isReparsePoint(srcSub); err != nil {
			return fmt.Errorf("service: inspect %s: %w", sub, err)
		} else if reparse {
			return fmt.Errorf("service: %s must not be a symlink or reparse point", sub)
		}
		if !srcInfo.IsDir() {
			return fmt.Errorf("service: %s is not a directory", sub)
		}

		if err := os.MkdirAll(dstSub, 0o700); err != nil {
			return fmt.Errorf("service: create %s: %w", sub, err)
		}
		if reparse, err := isReparsePoint(dstSub); err != nil {
			return fmt.Errorf("service: inspect target %s: %w", sub, err)
		} else if reparse {
			return fmt.Errorf("service: target %s must not be a symlink or reparse point", sub)
		}

		entries, err := os.ReadDir(srcSub)
		if err != nil {
			return fmt.Errorf("service: read %s: %w", sub, err)
		}
		exts := allowedExts[sub]
		synced := map[string]bool{}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || filepath.Base(name) != name {
				continue
			}
			srcFile := filepath.Join(srcSub, name)
			if reparse, err := isReparsePoint(srcFile); err != nil {
				return fmt.Errorf("service: inspect %s/%s: %w", sub, name, err)
			} else if reparse {
				return fmt.Errorf("service: %s/%s must not be a symlink or reparse point", sub, name)
			}
			if !exts[strings.ToLower(filepath.Ext(name))] {
				continue
			}
			if err := copyRegularFileBounded(srcFile, filepath.Join(dstSub, name), maxAssetBytes); err != nil {
				return err
			}
			synced[name] = true
		}
		if err := pruneAssetSubdir(dstSub, synced); err != nil {
			return err
		}
	}
	return nil
}

func pruneAssetSubdir(dstSub string, keep map[string]bool) error {
	entries, err := os.ReadDir(dstSub)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("service: list %s: %w", filepath.Base(dstSub), err)
	}
	for _, entry := range entries {
		if entry.IsDir() || keep[entry.Name()] {
			continue
		}
		_ = os.Remove(filepath.Join(dstSub, entry.Name()))
	}
	return nil
}

func copyRegularFileBounded(src, dst string, maxBytes int64) error {
	if reparse, err := isReparsePoint(src); err != nil {
		return fmt.Errorf("service: inspect %s: %w", filepath.Base(src), err)
	} else if reparse {
		return fmt.Errorf("service: %s must not be a symlink or reparse point", filepath.Base(src))
	}
	info, err := os.Lstat(src)
	if err != nil {
		return fmt.Errorf("service: stat %s: %w", filepath.Base(src), err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("service: %s is not a regular file", filepath.Base(src))
	}
	if info.Size() > maxBytes {
		return fmt.Errorf("service: %s exceeds %d bytes limit", filepath.Base(src), maxBytes)
	}

	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("service: open %s: %w", filepath.Base(src), err)
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return fmt.Errorf("service: temp file for %s: %w", filepath.Base(dst), err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	written, err := io.Copy(tmp, io.LimitReader(in, maxBytes+1))
	if err != nil {
		tmp.Close()
		return fmt.Errorf("service: copy %s: %w", filepath.Base(dst), err)
	}
	if written > maxBytes {
		tmp.Close()
		return fmt.Errorf("service: %s exceeds %d bytes limit", filepath.Base(src), maxBytes)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("service: close %s: %w", filepath.Base(dst), err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return fmt.Errorf("service: stage %s: %w", filepath.Base(dst), err)
	}
	return nil
}

// ResolveServiceAssets locates the engine and manifest for a service directory.
//
// Two layouts are supported, and only two:
//
//	protected (installed)  <dir>\mihomo.exe + <dir>\manifest.json
//	portable (dev/release) <dir>\resources\bin\mihomo.exe + <dir>\resources\manifest.json
//
// The protected layout is checked first because it is the one an installed service runs
// from, and a portable folder that happens to sit inside it must not shadow it.
func ResolveServiceAssets(serviceDir string) (enginePath, manifestPath string) {
	flatEngine := filepath.Join(serviceDir, "mihomo.exe")
	flatManifest := filepath.Join(serviceDir, "manifest.json")
	if fileExists(flatEngine) && fileExists(flatManifest) {
		return flatEngine, flatManifest
	}
	return filepath.Join(serviceDir, filepath.FromSlash(EngineRelativePath)), filepath.Join(serviceDir, "resources", "manifest.json")
}

// fileExists reports whether path names an existing file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// sidPattern is the shape of a Windows SID in string form.
//
// Strict because the SID is interpolated into a security descriptor: a value containing
// ")" or "(" would let a caller inject additional ACEs into the pipe's ACL and grant
// themselves access the descriptor was meant to refuse.
var sidPattern = regexp.MustCompile(`^S-1-5(-[0-9]+)+$`)

// BuildPipeSDDL produces the security descriptor for the service's pipe.
//
// SYSTEM and Administrators get full access, because a service must be manageable by
// the system it runs under. The installing user gets read and write, which is all a
// client needs and less than the ability to change the pipe's own security. Everyone
// else gets nothing: the absence of an ACE for "Everyone" or "Authenticated Users" is
// what makes this pipe private.
func BuildPipeSDDL(userSID string) (string, error) {
	sid := strings.TrimSpace(userSID)
	if sid == "" {
		return "", errors.New("service: no user SID; refusing to build a pipe ACL with no user")
	}
	if !sidPattern.MatchString(sid) {
		// The message says what was wrong with the shape, not the value: echoing a
		// malformed SID into a log is how a descriptor gets "debugged" into a hole.
		return "", fmt.Errorf("service: %q is not a user SID (want S-1-5-...)", redactSID(sid))
	}
	if strings.Count(sid, "-") < 3 {
		return "", fmt.Errorf("service: %q is not a user SID", redactSID(sid))
	}
	// D: DACL, P: protected - no inherited entries can widen what is granted below.
	// SY: LocalSystem GA (generic all). BA: Builtin Administrators GA.
	// The user: GRGW, read and write, which is a client's need and nothing more.
	return fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;%s)", sid), nil
}

// redactSID keeps the shape of a bad SID without echoing it whole.
func redactSID(sid string) string {
	if len(sid) <= 8 {
		return sid
	}
	return sid[:8] + "..."
}

// ValidateProtectedBinary resolves a candidate path and refuses anything outside the
// service's own engine locations.
//
// The checks are ordered from cheapest to most informative, and symlinks are resolved
// before the prefix test: a link inside the directory that points outside would
// otherwise pass a lexical comparison and run a program from anywhere on disk.
//
// Two layouts are accepted, matching ResolveServiceAssets: the protected install folder
// (the engine beside the manifest) and the portable folder (the engine in resources\bin).
// The protected layout is tighter - the engine must be exactly <dir>\mihomo.exe - because
// that folder is the one whose write permission is administrator-only.
func ValidateProtectedBinary(serviceDir, candidatePath string) (string, error) {
	if strings.TrimSpace(serviceDir) == "" {
		return "", errors.New("service: no service directory")
	}
	if strings.TrimSpace(candidatePath) == "" {
		// The default is the protected location, which is the only path a request ever
		// needs to reach.
		enginePath, _ := ResolveServiceAssets(serviceDir)
		candidatePath = enginePath
	}

	// A relative candidate is taken relative to the service directory, never to the
	// process's working directory: the service's working directory is not the caller's
	// to choose.
	if !filepath.IsAbs(candidatePath) {
		candidatePath = filepath.Join(serviceDir, candidatePath)
	}

	root, err := filepath.Abs(filepath.Clean(serviceDir))
	if err != nil {
		return "", fmt.Errorf("service: resolve service directory: %w", err)
	}
	candidate, err := filepath.Abs(filepath.Clean(candidatePath))
	if err != nil {
		return "", fmt.Errorf("service: resolve engine path: %w", err)
	}

	// ".." is resolved rather than refused, so "resources\..\..\evil.exe" is judged by
	// where it lands instead of by how it was spelled.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		// The directory may not exist yet during installation; the lexical comparison
		// is still meaningful.
		realRoot = root
	}
	if realCandidate, err := filepath.EvalSymlinks(candidate); err == nil {
		candidate = realCandidate
	}

	portableBin := filepath.Join(realRoot, "resources", "bin")
	flatEngine := filepath.Join(realRoot, "mihomo.exe")
	if !isWithin(candidate, portableBin) && !strings.EqualFold(candidate, flatEngine) {
		return "", fmt.Errorf("service: %s is not inside %s", filepath.Base(candidate), portableBin)
	}
	if ext := strings.ToLower(filepath.Ext(candidate)); ext != ".exe" {
		return "", fmt.Errorf("service: %s is not an executable", filepath.Base(candidate))
	}

	info, err := os.Stat(candidate)
	if err != nil {
		return "", fmt.Errorf("service: %s is missing", filepath.Base(candidate))
	}
	if info.IsDir() {
		return "", fmt.Errorf("service: %s is a directory", filepath.Base(candidate))
	}
	return candidate, nil
}

// isWithin reports whether path is root or below it.
//
// It compares with the separator appended, so "C:\Vane\resources\bin-evil" is not
// treated as being inside "C:\Vane\resources\bin". A plain prefix test gets that wrong,
// and that wrongness is a path-traversal hole.
func isWithin(path, root string) bool {
	if strings.EqualFold(path, root) {
		return true
	}
	sep := string(os.PathSeparator)
	return strings.HasPrefix(strings.ToLower(path), strings.ToLower(root)+sep)
}

// VerifyBinarySHA256 hashes a file and compares it with an expected digest.
//
// It returns the hash it computed whether or not it matched, so a caller can record
// what it actually ran.
func VerifyBinarySHA256(binaryPath, expectedHex string) (string, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return "", errors.New("service: no binary to hash")
	}
	expected := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(expected) != sha256.Size*2 {
		return "", fmt.Errorf("service: the expected digest is not a SHA-256 (%d chars)", len(expected))
	}

	file, err := os.Open(binaryPath)
	if err != nil {
		return "", fmt.Errorf("service: open %s: %w", filepath.Base(binaryPath), err)
	}
	defer file.Close()

	hasher := sha256.New()
	// A bounded copy: a substituted multi-gigabyte file should fail rather than be read
	// to the end before anyone notices.
	if _, err := io.CopyN(hasher, file, 512<<20); err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("service: read %s: %w", filepath.Base(binaryPath), err)
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if actual != expected {
		return actual, fmt.Errorf("service: engine digest mismatch (want %s, got %s)",
			shortHash(expected), shortHash(actual))
	}
	return actual, nil
}

// shortHash keeps a digest readable in a message.
func shortHash(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12] + "..."
}

// manifestEntry is one file's record in resources/manifest.json.
//
// The manifest is written by scripts/fetch-core.ps1 and tracked in git, so its shape is
// a fact rather than a guess: entries carry `name`, `kind` and `sha256`, not a path.
type manifestEntry struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// manifestShape is the parts of the manifest that are read.
type manifestShape struct {
	MihomoVersion string          `json:"mihomoVersion"`
	Files         []manifestEntry `json:"files"`
}

// ExpectedEngineSHA256FromManifest reads the engine's expected digest from the manifest.
//
// The manifest is the lockfile for the downloaded assets: it records what was
// downloaded and what it hashed to. Reading the expectation from there rather than from
// a constant means updating the engine is a manifest change, not a code change.
func ExpectedEngineSHA256FromManifest(manifestPath string) (string, error) {
	body, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", fmt.Errorf("service: read manifest: %w", err)
	}
	var manifest manifestShape
	if err := json.Unmarshal(body, &manifest); err != nil {
		return "", fmt.Errorf("service: parse manifest: %w", err)
	}

	// `kind: engine` is the reliable marker. Matching on the file name alone would also
	// work today, but the kind is what the manifest means by the entry.
	for _, file := range manifest.Files {
		name := filepath.Base(strings.ReplaceAll(file.Name, "/", `\`))
		if !strings.EqualFold(file.Kind, "engine") && !strings.EqualFold(name, "mihomo.exe") {
			continue
		}
		digest := strings.ToLower(strings.TrimSpace(file.SHA256))
		if len(digest) != sha256.Size*2 {
			return "", fmt.Errorf("service: the manifest's engine digest is not a SHA-256 (%d chars)", len(digest))
		}
		return digest, nil
	}
	return "", errors.New("service: the manifest records no engine digest")
}
