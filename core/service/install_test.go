package service

// Staging a portable install into the protected folder, with both machine-touching pieces
// replaced by fakes.
//
// The real ACL setter changes a machine-wide permission and the real SCM backend registers
// a service. A test that ran either would need administrator rights or, worse, succeed and
// leave a folder whose permissions it changed. So both are interfaces here, and every test
// uses t.TempDir().

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeACL records the descriptors it was asked to apply.
type fakeACL struct {
	mu     sync.Mutex
	locked map[string]string
	fail   error
}

func (f *fakeACL) LockDir(dir, sddl string) error {
	if f.fail != nil {
		return f.fail
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked == nil {
		f.locked = map[string]string{}
	}
	f.locked[dir] = sddl
	return nil
}

func (f *fakeACL) descriptorFor(dir string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sddl, ok := f.locked[dir]
	return sddl, ok
}

// portableTree builds a release folder shaped like dist\vane-win-x64.
//
// The engine's digest goes into the manifest, because the whole point of the staging step
// is that the two agree: a test that wrote an arbitrary digest would pass while the
// verification did nothing.
func portableTree(t *testing.T) (root, exePath, resources string) {
	t.Helper()
	root = t.TempDir()
	exePath = filepath.Join(root, "vane-service.exe")
	resources = filepath.Join(root, "resources")

	if err := os.MkdirAll(filepath.Join(resources, "bin"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(resources, "rules"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(exePath, []byte("service binary"), 0o755); err != nil {
		t.Fatalf("write service: %v", err)
	}
	engine := []byte("engine binary")
	if err := os.WriteFile(filepath.Join(resources, "bin", "mihomo.exe"), engine, 0o755); err != nil {
		t.Fatalf("write engine: %v", err)
	}
	if err := os.WriteFile(filepath.Join(resources, "rules", "geosite-cn.mrs"), []byte("mrs"), 0o644); err != nil {
		t.Fatalf("write rule: %v", err)
	}

	sum := sha256.Sum256(engine)
	manifest := manifestShape{
		MihomoVersion: "test",
		Files: []manifestEntry{{
			Name: "mihomo.exe", Kind: "engine", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(engine)),
		}},
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("encode manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(resources, "manifest.json"), body, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return root, exePath, resources
}

const testSID = "S-1-5-21-111-222-333-1001"

func TestStageAndInstallCopiesIntoTheProtectedFolder(t *testing.T) {
	_, exePath, resources := portableTree(t)
	target := filepath.Join(t.TempDir(), "Vane", "bin")

	acl := &fakeACL{}
	backend := &mockSCM{}

	stagedExe, err := StageAndInstall(StageInstallOptions{
		SourceExe:          exePath,
		SourceResourcesDir: resources,
		TargetDir:          target,
		UserSID:            testSID,
		Version:            "1.2.3",
		Backend:            backend,
		ACL:                acl,
	})
	if err != nil {
		t.Fatalf("StageAndInstall: %v", err)
	}

	// The three files are in the flat layout, which is what the service resolves first.
	for _, name := range []string{StagedExecutableName, StagedEngineName, StagedManifestName} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Errorf("%s was not staged: %v", name, err)
		}
	}
	if !strings.EqualFold(stagedExe, filepath.Join(target, StagedExecutableName)) {
		t.Errorf("staged path = %q, want it inside %q", stagedExe, target)
	}

	// The folder's DACL is the one that keeps an unelevated process from replacing the
	// engine the elevated service runs.
	sddl, ok := acl.descriptorFor(target)
	if !ok {
		t.Fatalf("the target folder was never locked")
	}
	if sddl != BuildInstallDirSDDL() {
		t.Errorf("locked with %q, want %q", sddl, BuildInstallDirSDDL())
	}

	// The registration names the staged executable and the installing user's SID, not
	// SYSTEM: the service runs as SYSTEM, and passing its own SID would build a pipe
	// the user could not connect to.
	backend.mu.Lock()
	installed, sids := append([]string(nil), backend.installed...), append([]string(nil), backend.userSIDs...)
	backend.mu.Unlock()
	if len(installed) != 1 || !strings.EqualFold(installed[0], stagedExe) {
		t.Errorf("registered %v, want [%s]", installed, stagedExe)
	}
	if len(sids) != 1 || sids[0] != testSID {
		t.Errorf("registered SID %v, want [%s]", sids, testSID)
	}

	// And the staged engine passes the same validator the service runs at startup.
	if _, err := ValidateProtectedBinary(target, ""); err != nil {
		t.Errorf("the service would refuse its own staged engine: %v", err)
	}
}

func TestStageAndInstallRefusesATamperedEngine(t *testing.T) {
	_, exePath, resources := portableTree(t)

	// The bytes change after the manifest was written: a download that was replaced.
	if err := os.WriteFile(filepath.Join(resources, "bin", "mihomo.exe"), []byte("something else"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}

	acl := &fakeACL{}
	backend := &mockSCM{}
	_, err := StageAndInstall(StageInstallOptions{
		SourceExe:          exePath,
		SourceResourcesDir: resources,
		TargetDir:          filepath.Join(t.TempDir(), "bin"),
		UserSID:            testSID,
		Backend:            backend,
		ACL:                acl,
	})
	if err == nil {
		t.Fatal("a mismatched engine digest should have been refused")
	}
	if !strings.Contains(err.Error(), "digest") && !strings.Contains(err.Error(), "mismatch") {
		t.Errorf("the error should say the digest did not match: %v", err)
	}

	// Nothing was registered, and no folder was locked: the refusal came before either.
	backend.mu.Lock()
	installed := len(backend.installed)
	backend.mu.Unlock()
	if installed != 0 {
		t.Errorf("a refused install still registered the service")
	}
	if len(acl.locked) != 0 {
		t.Errorf("a refused install still changed a folder's permissions: %v", acl.locked)
	}
}

func TestStageAndInstallRefusesAMissingManifest(t *testing.T) {
	_, exePath, resources := portableTree(t)
	if err := os.Remove(filepath.Join(resources, "manifest.json")); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if _, err := StageAndInstall(StageInstallOptions{
		SourceExe:          exePath,
		SourceResourcesDir: resources,
		TargetDir:          filepath.Join(t.TempDir(), "bin"),
		UserSID:            testSID,
		Backend:            &mockSCM{},
		ACL:                &fakeACL{},
	}); err == nil {
		t.Fatal("a folder with no manifest has no expectation to verify against, and must be refused")
	}
}

func TestStageAndInstallRefusesAMissingEngine(t *testing.T) {
	_, exePath, resources := portableTree(t)
	if err := os.Remove(filepath.Join(resources, "bin", "mihomo.exe")); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if _, err := StageAndInstall(StageInstallOptions{
		SourceExe:          exePath,
		SourceResourcesDir: resources,
		TargetDir:          filepath.Join(t.TempDir(), "bin"),
		UserSID:            testSID,
		Backend:            &mockSCM{},
		ACL:                &fakeACL{},
	}); err == nil {
		t.Fatal("a folder with no engine must be refused")
	}
}

func TestStageAndInstallRefusesAMalformedSID(t *testing.T) {
	_, exePath, resources := portableTree(t)

	// The SID becomes a service argument and a security descriptor. A value with a
	// paren in it would inject an ACE, so it is refused before anything is written.
	acl := &fakeACL{}
	backend := &mockSCM{}
	_, err := StageAndInstall(StageInstallOptions{
		SourceExe:          exePath,
		SourceResourcesDir: resources,
		TargetDir:          filepath.Join(t.TempDir(), "bin"),
		UserSID:            "S-1-5-21-1-2-3-1001)(A;;GA;;;WD",
		Backend:            backend,
		ACL:                acl,
	})
	if err == nil {
		t.Fatal("a malformed SID should have been refused")
	}
	backend.mu.Lock()
	installed := len(backend.installed)
	backend.mu.Unlock()
	if installed != 0 {
		t.Errorf("a malformed SID still registered the service")
	}
	if len(acl.locked) != 0 {
		t.Errorf("a malformed SID still changed a folder's permissions")
	}
}

func TestStageAndInstallRefusesARelativeSource(t *testing.T) {
	if _, err := StageAndInstall(StageInstallOptions{
		SourceExe: `vane-service.exe`,
		TargetDir: filepath.Join(t.TempDir(), "bin"),
		UserSID:   testSID,
		Backend:   &mockSCM{},
		ACL:       &fakeACL{},
	}); err == nil {
		t.Fatal("a relative source path points at the working directory, not the install")
	}
}

func TestStageAndInstallDefaultsTheResourcesDirectory(t *testing.T) {
	_, exePath, _ := portableTree(t)
	target := filepath.Join(t.TempDir(), "bin")

	// SourceResourcesDir is empty: the default is <dir(SourceExe)>\resources, which is
	// the portable layout.
	if _, err := StageAndInstall(StageInstallOptions{
		SourceExe: exePath,
		TargetDir: target,
		UserSID:   testSID,
		Backend:   &mockSCM{},
		ACL:       &fakeACL{},
	}); err != nil {
		t.Fatalf("the default resources directory should have been found: %v", err)
	}
}

func TestStageAndInstallStopsExistingServiceBeforeReplacingBinaries(t *testing.T) {
	_, exePath, resources := portableTree(t)
	target := filepath.Join(t.TempDir(), "Vane", "bin")
	backend := &mockSCM{status: SCMStatus{Installed: true, Running: true}}

	if _, err := StageAndInstall(StageInstallOptions{
		SourceExe:          exePath,
		SourceResourcesDir: resources,
		TargetDir:          target,
		UserSID:            testSID,
		Backend:            backend,
		ACL:                &fakeACL{},
	}); err != nil {
		t.Fatalf("StageAndInstall upgrade: %v", err)
	}
	backend.mu.Lock()
	removed := backend.removed
	installed := len(backend.installed)
	backend.mu.Unlock()
	if removed != 1 || installed != 1 {
		t.Fatalf("removed=%d installed=%d, want 1 and 1", removed, installed)
	}
}

// --- the two layouts --------------------------------------------------------

func TestResolveServiceAssetsPrefersTheFlatLayout(t *testing.T) {
	dir := t.TempDir()

	// Portable: only resources\ holds the engine.
	portable := filepath.Join(dir, "portable")
	if err := os.MkdirAll(filepath.Join(portable, "resources", "bin"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, name := range []string{filepath.Join("resources", "bin", "mihomo.exe"), filepath.Join("resources", "manifest.json")} {
		if err := os.WriteFile(filepath.Join(portable, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	engine, manifest := ResolveServiceAssets(portable)
	if !strings.EqualFold(engine, filepath.Join(portable, "resources", "bin", "mihomo.exe")) {
		t.Errorf("portable engine = %q", engine)
	}
	if !strings.EqualFold(manifest, filepath.Join(portable, "resources", "manifest.json")) {
		t.Errorf("portable manifest = %q", manifest)
	}

	// Protected: the engine is beside the manifest, and that layout wins.
	protected := filepath.Join(dir, "protected")
	if err := os.MkdirAll(filepath.Join(protected, "resources", "bin"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, name := range []string{filepath.Join("resources", "bin", "mihomo.exe"), filepath.Join("resources", "manifest.json"), "mihomo.exe", "manifest.json"} {
		if err := os.WriteFile(filepath.Join(protected, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	engine, manifest = ResolveServiceAssets(protected)
	if !strings.EqualFold(engine, filepath.Join(protected, "mihomo.exe")) {
		t.Errorf("protected engine = %q", engine)
	}
	if !strings.EqualFold(manifest, filepath.Join(protected, "manifest.json")) {
		t.Errorf("protected manifest = %q", manifest)
	}
}

func TestValidateProtectedBinaryAcceptsTheFlatLayout(t *testing.T) {
	dir := t.TempDir()
	engine := filepath.Join(dir, "mihomo.exe")
	if err := os.WriteFile(engine, []byte("engine"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	// Without the manifest the flat layout is not recognised, so this also proves the
	// pair is what selects it.
	if _, err := ValidateProtectedBinary(dir, ""); err == nil {
		t.Fatal("a flat engine with no manifest should not be accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	got, err := ValidateProtectedBinary(dir, "")
	if err != nil {
		t.Fatalf("the flat layout should be accepted: %v", err)
	}
	if !strings.EqualFold(got, engine) {
		t.Errorf("resolved %q, want %q", got, engine)
	}

	// A different executable in the same folder is still refused: the flat layout
	// permits exactly one name.
	other := filepath.Join(dir, "evil.exe")
	if err := os.WriteFile(other, []byte("evil"), 0o755); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := ValidateProtectedBinary(dir, other); err == nil {
		t.Fatal("an arbitrary executable beside the service should be refused")
	}
}

func TestBuildInstallDirSDDLKeepsUsersReadOnly(t *testing.T) {
	sddl := BuildInstallDirSDDL()

	if !strings.HasPrefix(sddl, "D:P") {
		t.Errorf("the DACL must be protected, got %q", sddl)
	}
	for _, want := range []string{"(A;OICI;GA;;;SY)", "(A;OICI;GA;;;BA)", "(A;OICI;GRGX;;;BU)"} {
		if !strings.Contains(sddl, want) {
			t.Errorf("the descriptor is missing %q: %s", want, sddl)
		}
	}
	// The absences are the security property: a folder holding the executable the
	// elevated service runs must not be writable by Everyone, Authenticated Users or any
	// interactive user.
	for _, refuse := range []string{";;;WD)", ";;;AU)", ";;;IU)"} {
		if strings.Contains(sddl, refuse) {
			t.Errorf("the descriptor grants write access to %q: %s", refuse, sddl)
		}
	}
	// Builtin Users gets read and execute, never write: GRGX has no write bit.
	if strings.Contains(sddl, "GW;;;BU") || strings.Contains(sddl, "GA;;;BU") {
		t.Errorf("Builtin Users was granted write access: %s", sddl)
	}
}
