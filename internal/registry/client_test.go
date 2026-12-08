package registry

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	fixtureIndex = "../../testdata/registry/index.json"
	fixtureURL   = "https://repo.packagist.org/p2/psr/log.json"
)

func mustRecorded(t *testing.T) *RecordedTransport {
	t.Helper()
	transport, err := NewRecordedTransport(fixtureIndex)
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	return transport
}

func TestGetJSONReplaysRecordedResponse(t *testing.T) {
	client := New(Options{Transport: mustRecorded(t), UserAgent: "test/0.0.0"})
	var doc struct {
		Packages map[string][]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := client.GetJSON(context.Background(), fixtureURL, &doc); err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if len(doc.Packages["psr/log"]) == 0 {
		t.Fatal("decoded no versions for psr/log")
	}
}

func TestGetUsesCache(t *testing.T) {
	transport := &countingTransport{inner: mustRecorded(t)}
	cache, err := NewDirCache(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatalf("NewDirCache: %v", err)
	}
	client := New(Options{Transport: transport, Cache: cache})
	for range 2 {
		if _, err := client.Get(context.Background(), fixtureURL); err != nil {
			t.Fatalf("Get: %v", err)
		}
	}
	if got := transport.calls.Load(); got != 1 {
		t.Errorf("transport calls = %d, want 1", got)
	}
}

func TestGetDeduplicatesConcurrentRequests(t *testing.T) {
	transport := &blockingTransport{
		inner:   mustRecorded(t),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	client := New(Options{Transport: transport})
	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := client.Get(context.Background(), fixtureURL)
			errs <- err
		}()
	}
	<-transport.started
	time.Sleep(50 * time.Millisecond)
	close(transport.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("Get: %v", err)
		}
	}
	if got := transport.calls.Load(); got != 1 {
		t.Errorf("transport calls = %d, want 1", got)
	}
}

func TestGetRejectsUnsupportedScheme(t *testing.T) {
	client := New(Options{Transport: mustRecorded(t)})
	if _, err := client.Get(context.Background(), "file:///tmp/x.json"); err == nil {
		t.Fatal("Get succeeded for file scheme, want error")
	}
}

func TestGetJSONRejectsInvalidJSON(t *testing.T) {
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, "not json"), nil
	})
	client := New(Options{Transport: transport})
	var dst map[string]any
	if err := client.GetJSON(context.Background(), "https://example.test/x", &dst); err == nil {
		t.Fatal("GetJSON succeeded for invalid JSON, want error")
	}
}

func TestHTTPErrorClassification(t *testing.T) {
	tests := []struct {
		status     int
		wantAuth   bool
		wantNotFnd bool
	}{
		{http.StatusUnauthorized, true, false},
		{http.StatusForbidden, true, false},
		{http.StatusNotFound, false, true},
		{http.StatusGone, false, true},
		{http.StatusInternalServerError, false, false},
	}
	for _, tc := range tests {
		transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
			return response(tc.status, ""), nil
		})
		client := New(Options{Transport: transport})
		_, err := client.Get(context.Background(), "https://example.test/x")
		if err == nil {
			t.Fatalf("status %d: Get succeeded, want error", tc.status)
		}
		if got := IsAuth(err); got != tc.wantAuth {
			t.Errorf("status %d: IsAuth = %v, want %v", tc.status, got, tc.wantAuth)
		}
		if got := IsNotFound(err); got != tc.wantNotFnd {
			t.Errorf("status %d: IsNotFound = %v, want %v", tc.status, got, tc.wantNotFnd)
		}
	}
}

func TestDirCacheTTL(t *testing.T) {
	cache, err := NewDirCache(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatalf("NewDirCache: %v", err)
	}
	now := time.Now()
	cache.now = func() time.Time { return now }
	if err := cache.Put("key", []byte("value")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if data, ok := cache.Get("key"); !ok || string(data) != "value" {
		t.Fatalf("Get = %q, %v; want %q, true", data, ok, "value")
	}
	now = now.Add(2 * time.Hour)
	if _, ok := cache.Get("key"); ok {
		t.Error("Get returned an expired entry")
	}
}

func TestDirCacheWithoutTTL(t *testing.T) {
	cache, err := NewDirCache(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("NewDirCache: %v", err)
	}
	cache.now = func() time.Time { return time.Now().Add(100 * 365 * 24 * time.Hour) }
	if err := cache.Put("key", []byte("value")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, ok := cache.Get("key"); !ok {
		t.Error("Get missed an entry in a cache without TTL")
	}
}

type countingTransport struct {
	inner http.RoundTripper
	calls atomic.Int64
}

func (t *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.calls.Add(1)
	return t.inner.RoundTrip(req)
}

type blockingTransport struct {
	inner   http.RoundTripper
	started chan struct{}
	release chan struct{}
	once    sync.Once
	calls   atomic.Int64
}

func (t *blockingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.calls.Add(1)
	t.once.Do(func() { close(t.started) })
	<-t.release
	return t.inner.RoundTrip(req)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func response(status int, body string) *http.Response {
	return &http.Response{
		Status:     http.StatusText(status),
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    nil,
	}
}

func TestGetWithAuthSkipsCacheAndSendsHeader(t *testing.T) {
	transport := &headerTransport{inner: mustRecorded(t)}
	cache, err := NewDirCache(t.TempDir(), time.Hour)
	if err != nil {
		t.Fatalf("NewDirCache: %v", err)
	}
	client := New(Options{Transport: transport, Cache: cache})
	for range 2 {
		if _, err := client.GetWithAuth(context.Background(), fixtureURL, "Bearer secret"); err != nil {
			t.Fatalf("GetWithAuth: %v", err)
		}
	}
	if got := transport.calls.Load(); got != 2 {
		t.Errorf("authenticated transport calls = %d, want 2 (no cache)", got)
	}
	if got := transport.lastHeader.Load(); got != "Bearer secret" {
		t.Errorf("Authorization = %q", got)
	}
	for range 2 {
		if _, err := client.Get(context.Background(), fixtureURL); err != nil {
			t.Fatalf("Get: %v", err)
		}
	}
	if got := transport.calls.Load(); got != 3 {
		t.Errorf("unauthenticated transport calls = %d, want 3 (cached)", got)
	}
}

type headerTransport struct {
	inner      http.RoundTripper
	calls      atomic.Int64
	lastHeader atomic.Value
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.calls.Add(1)
	t.lastHeader.Store(req.Header.Get("Authorization"))
	return t.inner.RoundTrip(req)
}
