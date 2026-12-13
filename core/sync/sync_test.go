package sync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
)

func fastTestKDF() *KDFParams {
	return &KDFParams{
		Algo:    KDFArgon2id,
		Time:    1,
		Memory:  8 * 1024,
		Threads: 1,
		KeyLen:  32,
	}
}

func TestCallbackAndMemorySecretBox(t *testing.T) {
	mem := NewMemorySecretBox()
	plain := []byte("top-secret-passphrase")

	sealed, err := mem.Seal(plain)
	if err != nil {
		t.Fatalf("MemorySecretBox.Seal: %v", err)
	}
	if bytes.Contains(sealed, plain) {
		t.Fatalf("MemorySecretBox leaked plaintext")
	}
	opened, err := mem.Open(sealed)
	if err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("MemorySecretBox.Open mismatch: %v", err)
	}

	// Different MemorySecretBox key must reject sealed data.
	other := NewMemorySecretBox()
	if _, err := other.Open(sealed); err == nil {
		t.Fatalf("expected foreign MemorySecretBox to reject ciphertext")
	}

	// CallbackSecretBox round-trip (Android Keystore bridge pattern).
	cb := NewCallbackSecretBox(
		func(b []byte) ([]byte, error) {
			out := make([]byte, len(b))
			for i := range b {
				out[i] = b[i] ^ 0x5A
			}
			return out, nil
		},
		func(b []byte) ([]byte, error) {
			out := make([]byte, len(b))
			for i := range b {
				out[i] = b[i] ^ 0x5A
			}
			return out, nil
		},
	)
	cbSealed, err := cb.Seal(plain)
	if err != nil {
		t.Fatalf("CallbackSecretBox.Seal: %v", err)
	}
	cbOpened, err := cb.Open(cbSealed)
	if err != nil || !bytes.Equal(cbOpened, plain) {
		t.Fatalf("CallbackSecretBox.Open mismatch: %v", err)
	}
}

func TestEnvelopeEncryptionPreservesCommentsAndRejectsTampering(t *testing.T) {
	yamlWithComments := []byte(`# 1. 主力与备用订阅源（手写注释 100% 保留）
providers:
  - id: main
    name: 主力专线
    url: https://sub.secret-airport.example/api/v1/client/subscribe?token=SUPER_SECRET_TOKEN
    enabled: true

# 2. 自建节点
nodes:
  - id: us-self
    uri: vless://11111111-2222-3333-4444-555555555555@198.51.100.10:443#US
`)

	rawEnv, err := SealEnvelope(Payload{
		YAML:       yamlWithComments,
		DeviceName: "Win11-RTX5060",
		UpdatedAt:  1765000000,
	}, "strong-sync-passphrase", fastTestKDF())
	if err != nil {
		t.Fatalf("SealEnvelope: %v", err)
	}

	// Compact JSON verification + zero plaintext leakage on WebDAV wire.
	if bytes.Contains(rawEnv, []byte("\n")) {
		t.Fatalf("expected compact JSON envelope without newlines, got:\n%s", rawEnv)
	}
	for _, secretToken := range []string{"SUPER_SECRET_TOKEN", "secret-airport", "11111111-2222", "主力专线"} {
		if bytes.Contains(rawEnv, []byte(secretToken)) {
			t.Fatalf("plaintext %q leaked into outer WebDAV envelope!", secretToken)
		}
	}

	// Round-trip decryption preserves exact YAML bytes & comments.
	got, err := OpenEnvelope(rawEnv, "strong-sync-passphrase")
	if err != nil {
		t.Fatalf("OpenEnvelope: %v", err)
	}
	if !bytes.Equal(got.YAML, yamlWithComments) {
		t.Fatalf("decrypted YAML bytes differed from input")
	}
	if got.DeviceName != "Win11-RTX5060" || got.UpdatedAt != 1765000000 {
		t.Fatalf("unexpected payload metadata: %+v", got)
	}

	// Wrong passphrase -> ErrWrongPassphrase.
	if _, err := OpenEnvelope(rawEnv, "wrong-passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("want ErrWrongPassphrase on wrong passphrase, got %v", err)
	}

	// Tamper with ciphertext -> ErrWrongPassphrase.
	var env Envelope
	if err := json.Unmarshal(rawEnv, &env); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	tamperedCipher := env
	tamperedCipher.Ciphertext = "AAAA" + env.Ciphertext[4:]
	b1, _ := json.Marshal(tamperedCipher)
	if _, err := OpenEnvelope(b1, "strong-sync-passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("want ErrWrongPassphrase on ciphertext tamper, got %v", err)
	}

	// Tamper with AAD-bound KDF header parameter -> ErrWrongPassphrase (or validation refusal).
	tamperedAAD := env
	tamperedAAD.KDF.Time = 2
	b2, _ := json.Marshal(tamperedAAD)
	if _, err := OpenEnvelope(b2, "strong-sync-passphrase"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("want ErrWrongPassphrase on KDF AAD tamper, got %v", err)
	}

	// Hostile DoS KDF memory parameter -> rejected before allocation.
	hostileDoS := env
	hostileDoS.KDF.Memory = 16 * 1024 * 1024 // 16 GiB
	b3, _ := json.Marshal(hostileDoS)
	if _, err := OpenEnvelope(b3, "strong-sync-passphrase"); err == nil {
		t.Fatalf("expected hostile KDF memory cost to be rejected")
	}
}

// memWebDAVServer implements an RFC 4918 WebDAV test server supporting Basic Auth,
// hierarchical MKCOL (returning 409 if parent missing, 405 if already exists),
// GET/HEAD with content-SHA ETag, PUT, MOVE (Destination + Overwrite), and DELETE.
type memWebDAVServer struct {
	mu    gosync.Mutex
	user  string
	pass  string
	dirs  map[string]bool
	files map[string][]byte
}

func newMemWebDAVServer(user, pass string) *memWebDAVServer {
	return &memWebDAVServer{
		user:  user,
		pass:  pass,
		dirs:  map[string]bool{"/": true},
		files: make(map[string][]byte),
	}
}

func (s *memWebDAVServer) etagFor(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

func (s *memWebDAVServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || u != s.user || p != s.pass {
		w.Header().Set("WWW-Authenticate", `Basic realm="webdav"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cleanPath := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))

	switch r.Method {
	case "MKCOL":
		if s.dirs[cleanPath] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parent := path.Dir(cleanPath)
		if !s.dirs[parent] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		s.dirs[cleanPath] = true
		w.WriteHeader(http.StatusCreated)

	case http.MethodGet, http.MethodHead:
		data, exists := s.files[cleanPath]
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", s.etagFor(data))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}

	case http.MethodPut:
		parent := path.Dir(cleanPath)
		if !s.dirs[parent] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, existed := s.files[cleanPath]
		s.files[cleanPath] = body
		w.Header().Set("ETag", s.etagFor(body))
		if existed {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}

	case "MOVE":
		src, exists := s.files[cleanPath]
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		destHeader := r.Header.Get("Destination")
		destURL, err := url.Parse(destHeader)
		if err != nil || destURL.Path == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		destPath := path.Clean(destURL.Path)
		if !s.dirs[path.Dir(destPath)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		_, destExisted := s.files[destPath]
		if destExisted && r.Header.Get("Overwrite") == "F" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		s.files[destPath] = src
		delete(s.files, cleanPath)
		w.Header().Set("ETag", s.etagFor(src))
		if destExisted {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}

	case http.MethodDelete:
		delete(s.files, cleanPath)
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestWebDAVSyncConflictAndMandatoryBakProtection(t *testing.T) {
	ctx := context.Background()
	dav := newMemWebDAVServer("alice", "webdav-app-pass-99")
	srv := httptest.NewServer(dav)
	defer srv.Close()

	dirA := t.TempDir()
	dirB := t.TempDir()

	mgrA, err := NewManager(ManagerOptions{
		DataDir:   dirA,
		SecretBox: NewMemorySecretBox(),
		KDFParams: fastTestKDF(),
	})
	if err != nil {
		t.Fatalf("NewManager A: %v", err)
	}
	mgrB, err := NewManager(ManagerOptions{
		DataDir:   dirB,
		SecretBox: NewMemorySecretBox(),
		KDFParams: fastTestKDF(),
	})
	if err != nil {
		t.Fatalf("NewManager B: %v", err)
	}

	// Point BaseURL to a nested uncreated collection (/dav/user/vane) to test multi-segment MKCOL.
	cfgA := Config{
		BaseURL:    srv.URL + "/dav/user/vane",
		Username:   "alice",
		DeviceName: "Desktop-Win11",
	}
	cfgB := Config{
		BaseURL:    srv.URL + "/dav/user/vane",
		Username:   "alice",
		DeviceName: "Xiaomi-18-Fold",
	}
	sec := Secrets{
		Password:   "webdav-app-pass-99",
		Passphrase: "shared-e2e-passphrase",
	}

	if err := mgrA.Configure(cfgA, sec); err != nil {
		t.Fatalf("mgrA.Configure: %v", err)
	}
	if err := mgrB.Configure(cfgB, sec); err != nil {
		t.Fatalf("mgrB.Configure: %v", err)
	}

	// Verify sync-secrets.bin on disk never contains plaintext password or passphrase.
	sealedDisk, err := os.ReadFile(filepath.Join(dirA, secretsFileName))
	if err != nil {
		t.Fatalf("read sync-secrets.bin: %v", err)
	}
	if bytes.Contains(sealedDisk, []byte("webdav-app-pass-99")) ||
		bytes.Contains(sealedDisk, []byte("shared-e2e-passphrase")) {
		t.Fatalf("sync-secrets.bin leaked plaintext credentials on disk")
	}

	// 1. Device A writes v1 vane.yaml (with handwritten comments) and pushes.
	yamlV1 := []byte("# Device A initial rules\nroutes:\n  - match: domain:claude.ai\n    to: proxy\n")
	if err := os.WriteFile(mgrA.ConfigPath(), yamlV1, 0o600); err != nil {
		t.Fatalf("write A v1: %v", err)
	}
	resPush, err := mgrA.Push(ctx, SyncOptions{})
	if err != nil {
		t.Fatalf("mgrA.Push v1: %v", err)
	}
	if resPush.Action != ActionPushed || resPush.ETag == "" {
		t.Fatalf("unexpected push result: %+v", resPush)
	}

	// 2. Device B (no local vane.yaml yet) pulls cleanly.
	resPullB, err := mgrB.Pull(ctx, SyncOptions{})
	if err != nil {
		t.Fatalf("mgrB.Pull v1: %v", err)
	}
	if resPullB.Action != ActionPulled || resPullB.BackupWritten {
		t.Fatalf("unexpected first pull result: %+v", resPullB)
	}
	gotB1, _ := os.ReadFile(mgrB.ConfigPath())
	if !bytes.Equal(gotB1, yamlV1) {
		t.Fatalf("Device B YAML mismatch after pull")
	}

	// 3. Device A edits to v2 and syncs (fast-forward push); Device B syncs (fast-forward pull).
	// Because Device B already had v1 vane.yaml on disk, overwriting it with v2 MUST write vane.yaml.bak!
	yamlV2 := []byte("# Device A updated v2\nroutes:\n  - match: suffix:anthropic.com\n    to: proxy\n")
	if err := os.WriteFile(mgrA.ConfigPath(), yamlV2, 0o600); err != nil {
		t.Fatalf("write A v2: %v", err)
	}
	if res, err := mgrA.Sync(ctx, SyncOptions{}); err != nil || res.Action != ActionPushed {
		t.Fatalf("mgrA.Sync v2 expected ActionPushed, got %+v, err=%v", res, err)
	}

	resSyncB, err := mgrB.Sync(ctx, SyncOptions{})
	if err != nil {
		t.Fatalf("mgrB.Sync v2: %v", err)
	}
	if resSyncB.Action != ActionPulled || !resSyncB.BackupWritten {
		t.Fatalf("expected fast-forward pull on B to write .bak, got %+v", resSyncB)
	}
	bakB1, err := os.ReadFile(mgrB.BackupPath())
	if err != nil || !bytes.Equal(bakB1, yamlV1) {
		t.Fatalf("expected vane.yaml.bak to hold v1 bytes, got %q (err=%v)", bakB1, err)
	}

	// 4. Concurrent offline edits on BOTH Device A and Device B -> *ConflictError!
	yamlA3 := []byte("# Device A concurrent edit v3-desktop\nroutes:\n  - match: ruleset:ai\n    to: us-auto\n")
	yamlB3 := []byte("# Device B handwritten mobile rule v3-fold\nroutes:\n  - match: app:com.tencent.mm\n    to: direct\n")

	if err := os.WriteFile(mgrA.ConfigPath(), yamlA3, 0o600); err != nil {
		t.Fatalf("write A v3: %v", err)
	}
	if err := os.WriteFile(mgrB.ConfigPath(), yamlB3, 0o600); err != nil {
		t.Fatalf("write B v3: %v", err)
	}

	// Device A pushes v3-desktop first.
	if _, err := mgrA.Push(ctx, SyncOptions{}); err != nil {
		t.Fatalf("mgrA.Push v3: %v", err)
	}

	// Device B calls Sync(Force: false) -> MUST return *ConflictError and NOT overwrite yamlB3!
	_, err = mgrB.Sync(ctx, SyncOptions{Force: false})
	var conflictErr *ConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected *ConflictError on concurrent Sync, got %v", err)
	}
	if conflictErr.RemoteDevice != "Desktop-Win11" ||
		conflictErr.LocalSHA256 != SHA256Hex(yamlB3) ||
		conflictErr.RemoteSHA256 != SHA256Hex(yamlA3) ||
		conflictErr.RemoteUpdatedAt == 0 {
		t.Fatalf("unexpected ConflictError fields: %+v", conflictErr)
	}

	// Pull(Force: false) and Push(Force: false) on Device B also return *ConflictError.
	if _, err := mgrB.Pull(ctx, SyncOptions{Force: false}); !errors.As(err, &conflictErr) {
		t.Fatalf("expected *ConflictError on non-forced Pull, got %v", err)
	}
	if _, err := mgrB.Push(ctx, SyncOptions{Force: false}); !errors.As(err, &conflictErr) {
		t.Fatalf("expected *ConflictError on non-forced Push, got %v", err)
	}

	// Confirm Device B's local vane.yaml was NOT silently overwritten during conflict errors.
	stillB3, _ := os.ReadFile(mgrB.ConfigPath())
	if !bytes.Equal(stillB3, yamlB3) {
		t.Fatalf("Device B local vane.yaml was mutated despite ConflictError!")
	}

	// 5. User chooses Force Pull on Device B: MUST atomically back up yamlB3 to vane.yaml.bak first!
	forceRes, err := mgrB.Pull(ctx, SyncOptions{Force: true})
	if err != nil {
		t.Fatalf("mgrB.Pull(Force: true): %v", err)
	}
	if forceRes.Action != ActionPulled || !forceRes.BackupWritten {
		t.Fatalf("expected Force Pull to write .bak, got %+v", forceRes)
	}
	finalB, _ := os.ReadFile(mgrB.ConfigPath())
	if !bytes.Equal(finalB, yamlA3) {
		t.Fatalf("expected Device B vane.yaml updated to yamlA3")
	}
	savedBakB3, err := os.ReadFile(mgrB.BackupPath())
	if err != nil || !bytes.Equal(savedBakB3, yamlB3) {
		t.Fatalf("CRITICAL: vane.yaml.bak did not preserve Device B's overwritten yamlB3! got %q (err=%v)", savedBakB3, err)
	}
}

func TestWebDAVProxyFallbackDualLeg(t *testing.T) {
	ctx := context.Background()
	dav := newMemWebDAVServer("bob", "pass123")

	// Simulate an HTTP proxy server that forwards requests to dav while the remote
	// origin "http://overseas-dav.invalid" is unreachable directly.
	var proxyHits int
	var mu gosync.Mutex
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxyHits++
		mu.Unlock()
		dav.ServeHTTP(w, r)
	}))
	defer proxySrv.Close()

	dir := t.TempDir()
	mgr, err := NewManager(ManagerOptions{
		DataDir:      dir,
		SecretBox:    NewMemorySecretBox(),
		KDFParams:    fastTestKDF(),
		ProxyURLFunc: func() string { return proxySrv.URL },
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if err := mgr.Configure(Config{
		BaseURL:    "http://127.0.0.1:1/dav", // port 1 refuses direct TCP immediately -> falls back to proxySrv
		Username:   "bob",
		DeviceName: "Win11",
	}, Secrets{
		Password:   "pass123",
		Passphrase: "proxy-fallback-passphrase",
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	content := []byte("# synced through local mixed-port proxy fallback\nproviders: []\n")
	if err := os.WriteFile(mgr.ConfigPath(), content, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	res, err := mgr.Push(ctx, SyncOptions{})
	if err != nil {
		t.Fatalf("Push via proxy fallback failed: %v", err)
	}
	if res.Action != ActionPushed {
		t.Fatalf("expected ActionPushed, got %+v", res)
	}
	mu.Lock()
	hits := proxyHits
	mu.Unlock()
	if hits == 0 {
		t.Fatalf("expected requests to succeed via ProxyURLFunc fallback leg")
	}

	// Also verify reverse fallback: broken local proxy falls back to reachable direct WebDAV!
	directSrv := httptest.NewServer(dav)
	defer directSrv.Close()

	dir2 := t.TempDir()
	mgr2, err := NewManager(ManagerOptions{
		DataDir:      dir2,
		SecretBox:    NewMemorySecretBox(),
		KDFParams:    fastTestKDF(),
		ProxyURLFunc: func() string { return "http://127.0.0.1:1" }, // dead proxy -> direct works
	})
	if err != nil {
		t.Fatalf("NewManager 2: %v", err)
	}
	if err := mgr2.Configure(Config{
		BaseURL:    directSrv.URL + "/dav",
		Username:   "bob",
		DeviceName: "Fold",
	}, Secrets{
		Password:   "pass123",
		Passphrase: "proxy-fallback-passphrase",
	}); err != nil {
		t.Fatalf("Configure 2: %v", err)
	}
	pullRes, err := mgr2.Pull(ctx, SyncOptions{})
	if err != nil {
		t.Fatalf("Pull with dead proxy + live direct failed: %v", err)
	}
	if pullRes.Action != ActionPulled {
		t.Fatalf("expected ActionPulled, got %+v", pullRes)
	}
	gotBytes, _ := os.ReadFile(mgr2.ConfigPath())
	if !bytes.Equal(gotBytes, content) {
		t.Fatalf("pulled content mismatch: %s", fmt.Sprintf("%q", gotBytes))
	}
}

func TestWebDAVRejectsInvalidRemoteYAMLWithoutMutatingLocalFiles(t *testing.T) {
	ctx := context.Background()
	dav := newMemWebDAVServer("alice", "webdav-app-pass-99")
	srv := httptest.NewServer(dav)
	defer srv.Close()

	dirWriter := t.TempDir()
	dirGuarded := t.TempDir()

	// Writer simulates an unvalidated peer uploading a baseline and then corrupt YAML.
	mgrWriter, err := NewManager(ManagerOptions{
		DataDir:   dirWriter,
		SecretBox: NewMemorySecretBox(),
		KDFParams: fastTestKDF(),
	})
	if err != nil {
		t.Fatalf("NewManager writer: %v", err)
	}

	validateErr := errors.New("config: syntax error in vane.yaml")
	mgrGuarded, err := NewManager(ManagerOptions{
		DataDir:   dirGuarded,
		SecretBox: NewMemorySecretBox(),
		KDFParams: fastTestKDF(),
		ValidateFunc: func(raw []byte) error {
			if bytes.Contains(raw, []byte("CORRUPT_YAML")) {
				return validateErr
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager guarded: %v", err)
	}

	sec := Secrets{Password: "webdav-app-pass-99", Passphrase: "shared-e2e-passphrase"}
	if err := mgrWriter.Configure(Config{BaseURL: srv.URL + "/dav/vane", Username: "alice", DeviceName: "Peer"}, sec); err != nil {
		t.Fatalf("Configure writer: %v", err)
	}
	if err := mgrGuarded.Configure(Config{BaseURL: srv.URL + "/dav/vane", Username: "alice", DeviceName: "Local"}, sec); err != nil {
		t.Fatalf("Configure guarded: %v", err)
	}

	// 1. Establish shared valid baseline v1 on both peers.
	validV1 := []byte("# intact local config\nroutes:\n  - match: domain:example.com\n    to: proxy\n")
	if err := os.WriteFile(mgrWriter.ConfigPath(), validV1, 0o600); err != nil {
		t.Fatalf("write writer v1: %v", err)
	}
	if _, err := mgrWriter.Push(ctx, SyncOptions{}); err != nil {
		t.Fatalf("Push v1: %v", err)
	}
	if _, err := mgrGuarded.Pull(ctx, SyncOptions{}); err != nil {
		t.Fatalf("Pull v1: %v", err)
	}

	statePath := filepath.Join(dirGuarded, stateFileName)
	stateBefore, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read sync-state.json before corrupt pull: %v", err)
	}

	// 2. Remote peer pushes corrupt YAML bytes.
	corruptV2 := []byte("providers: [\n  CORRUPT_YAML: ::: unclosed\n")
	if err := os.WriteFile(mgrWriter.ConfigPath(), corruptV2, 0o600); err != nil {
		t.Fatalf("write corrupt v2: %v", err)
	}
	if _, err := mgrWriter.Push(ctx, SyncOptions{}); err != nil {
		t.Fatalf("Push corrupt v2: %v", err)
	}

	// 3. Guarded peer attempts Sync, Pull, and Pull(Force: true); all must fail validation
	// and leave vane.yaml, vane.yaml.bak, and sync-state.json completely untouched.
	for _, tc := range []struct {
		name string
		fn   func() (SyncResult, error)
	}{
		{"Sync", func() (SyncResult, error) { return mgrGuarded.Sync(ctx, SyncOptions{}) }},
		{"Pull", func() (SyncResult, error) { return mgrGuarded.Pull(ctx, SyncOptions{}) }},
		{"ForcePull", func() (SyncResult, error) { return mgrGuarded.Pull(ctx, SyncOptions{Force: true}) }},
	} {
		if _, err := tc.fn(); !errors.Is(err, validateErr) {
			t.Fatalf("%s: expected validation error %v, got %v", tc.name, validateErr, err)
		}
		gotLocal, err := os.ReadFile(mgrGuarded.ConfigPath())
		if err != nil {
			t.Fatalf("%s: read local vane.yaml: %v", tc.name, err)
		}
		if !bytes.Equal(gotLocal, validV1) {
			t.Fatalf("%s: local vane.yaml was mutated to %q", tc.name, gotLocal)
		}
		if _, err := os.Stat(mgrGuarded.BackupPath()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: unexpected .bak written on rejected remote YAML (err=%v)", tc.name, err)
		}
		stateAfter, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatalf("%s: read sync-state.json: %v", tc.name, err)
		}
		if !bytes.Equal(stateAfter, stateBefore) {
			t.Fatalf("%s: sync-state.json was mutated despite rejected remote YAML", tc.name)
		}
	}
}

func TestConfigurePreservesExistingSecretsWhenBlank(t *testing.T) {
	ctx := context.Background()
	dav := newMemWebDAVServer("alice", "init-app-pass")
	srv := httptest.NewServer(dav)
	defer srv.Close()

	dir := t.TempDir()
	mgr, err := NewManager(ManagerOptions{
		DataDir:   dir,
		SecretBox: NewMemorySecretBox(),
		KDFParams: fastTestKDF(),
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if mgr.Configured() {
		t.Fatal("expected Configured() == false before initial Configure")
	}

	baseCfg := Config{
		BaseURL:    srv.URL + "/dav/vane",
		Username:   "alice",
		DeviceName: "Win11-Initial",
	}

	// First-time Configure with blank Passphrase must still fail.
	if err := mgr.Configure(baseCfg, Secrets{Password: "init-app-pass", Passphrase: ""}); err == nil {
		t.Fatal("expected initial Configure with blank Passphrase to fail")
	}

	// Valid initial Configure.
	if err := mgr.Configure(baseCfg, Secrets{
		Password:   "init-app-pass",
		Passphrase: "init-e2e-passphrase",
	}); err != nil {
		t.Fatalf("initial Configure: %v", err)
	}
	if !mgr.Configured() {
		t.Fatal("expected Configured() == true after initial Configure")
	}

	yamlBytes := []byte("routes:\n  - match: ruleset:ads\n    to: block\n")
	if err := os.WriteFile(mgr.ConfigPath(), yamlBytes, 0o600); err != nil {
		t.Fatalf("write vane.yaml: %v", err)
	}

	// 1. Re-Configure with BOTH Password="" and Passphrase="" (updating DeviceName) must preserve both secrets.
	updatedCfg := baseCfg
	updatedCfg.DeviceName = "Win11-Renamed"
	if err := mgr.Configure(updatedCfg, Secrets{Password: "", Passphrase: ""}); err != nil {
		t.Fatalf("re-Configure with blank secrets failed: %v", err)
	}
	if _, err := mgr.Push(ctx, SyncOptions{}); err != nil {
		t.Fatalf("Push after blank-secret re-Configure failed (Password not preserved?): %v", err)
	}
	dav.mu.Lock()
	rawEnv := append([]byte(nil), dav.files["/dav/vane"+DefaultRemotePath]...)
	dav.mu.Unlock()
	opened, err := OpenEnvelope(rawEnv, "init-e2e-passphrase")
	if err != nil || opened.DeviceName != "Win11-Renamed" {
		t.Fatalf("expected preserved passphrase & updated DeviceName, got opened=%+v err=%v", opened, err)
	}

	// 2. Rotate ONLY WebDAV Password while keeping Passphrase blank.
	dav.mu.Lock()
	dav.pass = "rotated-app-pass"
	dav.mu.Unlock()
	if err := mgr.Configure(updatedCfg, Secrets{Password: "rotated-app-pass", Passphrase: ""}); err != nil {
		t.Fatalf("re-Configure rotating only Password failed: %v", err)
	}
	if err := mgr.TestConnection(ctx); err != nil {
		t.Fatalf("TestConnection with rotated Password failed: %v", err)
	}

	// 3. Rotate ONLY Passphrase while keeping Password blank.
	if err := mgr.Configure(updatedCfg, Secrets{Password: "", Passphrase: "rotated-e2e-passphrase"}); err != nil {
		t.Fatalf("re-Configure rotating only Passphrase failed: %v", err)
	}
	yamlV2 := []byte("routes:\n  - match: domain:claude.ai\n    to: proxy\n")
	if err := os.WriteFile(mgr.ConfigPath(), yamlV2, 0o600); err != nil {
		t.Fatalf("write vane.yaml v2: %v", err)
	}
	if _, err := mgr.Push(ctx, SyncOptions{Force: true}); err != nil {
		t.Fatalf("Push with rotated Passphrase & preserved Password failed: %v", err)
	}
	dav.mu.Lock()
	rawEnv2 := append([]byte(nil), dav.files["/dav/vane"+DefaultRemotePath]...)
	dav.mu.Unlock()
	if _, err := OpenEnvelope(rawEnv2, "rotated-e2e-passphrase"); err != nil {
		t.Fatalf("OpenEnvelope with rotated passphrase failed: %v", err)
	}
}
