package probe

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// proxyAddrFor returns an address such that MeasureBandwidth, which routes through an
// HTTP proxy, reaches the test server. The server itself acts as the "proxy": an HTTP
// proxy receives an absolute-URI GET, which the handler answers directly.
func proxyAddrFor(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestMeasureBandwidthFullCap(t *testing.T) {
	body := strings.Repeat("x", 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 4; i++ {
			_, _ = w.Write([]byte(body))
		}
	}))
	defer srv.Close()

	info, err := MeasureBandwidth(context.Background(), proxyAddrFor(t, srv), "http://example.test/blob", 2<<20, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if info.Bytes != 2<<20 || info.BytesPerSec <= 0 || info.Error != "" {
		t.Fatalf("info: %+v", info)
	}
}

func TestMeasureBandwidthTimeoutMidStreamIsSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10485760")
		_, _ = w.Write([]byte(strings.Repeat("x", 64<<10)))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()

	info, err := MeasureBandwidth(context.Background(), proxyAddrFor(t, srv), "http://example.test/blob", DefaultBandwidthMaxBytes, 300*time.Millisecond)
	if err != nil {
		t.Fatalf("a deadline after bytes arrived should succeed: %v", err)
	}
	if info.Bytes != 64<<10 || info.BytesPerSec <= 0 {
		t.Fatalf("info: %+v", info)
	}
}

func TestMeasureBandwidthNon200AndEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	info, err := MeasureBandwidth(context.Background(), proxyAddrFor(t, srv), "http://example.test/blob", 0, time.Second)
	if err == nil || info.Error == "" || info.BytesPerSec != 0 {
		t.Fatalf("want failure, got %+v %v", info, err)
	}

	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer empty.Close()
	if _, err := MeasureBandwidth(context.Background(), proxyAddrFor(t, empty), "http://example.test/blob", 0, time.Second); err == nil {
		t.Fatal("an empty body must fail")
	}
}

func TestMeasureBandwidthCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("x"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	if _, err := MeasureBandwidth(ctx, proxyAddrFor(t, srv), "http://example.test/blob", 0, 5*time.Second); err == nil {
		t.Fatal("a cancelled run must fail")
	}
}

func TestMeasureBandwidthDialFailure(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	if _, err := MeasureBandwidth(context.Background(), addr, "http://example.test/blob", 0, time.Second); err == nil {
		t.Fatal("a dead proxy must fail")
	}
}

func TestBandwidthStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "bandwidth-cache.json")
	s := NewBandwidthStore(path)
	s.Set("HK-01", BandwidthInfo{BytesPerSec: 123, Bytes: 10, DurationMs: 1, TestedAt: 5})
	got, ok := NewBandwidthStore(path).Get("HK-01")
	if !ok || got.BytesPerSec != 123 {
		t.Fatalf("round trip: %+v %v", got, ok)
	}
	if _, ok := s.Get("missing"); ok {
		t.Fatal("unexpected hit")
	}
}
