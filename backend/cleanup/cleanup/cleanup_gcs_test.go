package cleanup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cloud.google.com/go/storage"
	"golang.org/x/time/rate"
)

const gcsTestBucket = "bkt"
const gcsObjectPrefix = "/storage/v1/b/" + gcsTestBucket + "/o/"

// fakeGCS emulates the GCS JSON API object DELETE endpoint.
type fakeGCS struct {
	mu       sync.Mutex
	calls    map[string]int
	inflight atomic.Int32
	peak     atomic.Int32
	gate     chan struct{}
	gateOnce sync.Once
	gateAt   int32
	status   func(key string, call int) int
}

// newFakeGCS starts the server & points the storage client at it. When gateAt > 0
// requests block until that many are in flight.
func newFakeGCS(t *testing.T, gateAt int32, status func(key string, call int) int) (*fakeGCS, *storage.Client) {
	t.Helper()
	f := &fakeGCS{calls: map[string]int{}, gate: make(chan struct{}), gateAt: gateAt, status: status}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("STORAGE_EMULATOR_HOST", srv.Listener.Addr().String())
	client, err := storage.NewClient(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return f, client
}

// ServeHTTP records the call & replies with the configured status.
func (f *fakeGCS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete || !strings.HasPrefix(r.URL.Path, gcsObjectPrefix) {
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, gcsObjectPrefix)
	call := f.record(key)
	f.enter()
	defer f.inflight.Add(-1)
	if !f.waitGate(r.Context()) {
		return
	}
	code := f.status(key, call)
	if code == http.StatusNoContent {
		w.WriteHeader(code)
		return
	}
	http.Error(w, `{"error":{"code":`+fmt.Sprint(code)+`,"message":"x"}}`, code)
}

// record bumps & returns the call count for key.
func (f *fakeGCS) record(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[key]++
	return f.calls[key]
}

// enter bumps in-flight, tracks the peak & opens the gate at gateAt.
func (f *fakeGCS) enter() {
	n := f.inflight.Add(1)
	for p := f.peak.Load(); n > p && !f.peak.CompareAndSwap(p, n); p = f.peak.Load() {
	}
	if f.gateAt > 0 && n >= f.gateAt {
		f.gateOnce.Do(func() { close(f.gate) })
	}
}

// waitGate blocks until the gate opens, the request ends or a timeout. It reports whether to proceed.
func (f *fakeGCS) waitGate(ctx context.Context) bool {
	if f.gateAt == 0 {
		return true
	}
	select {
	case <-f.gate:
		return true
	case <-ctx.Done():
		return false
	case <-time.After(10 * time.Second):
		return false
	}
}

func (f *fakeGCS) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[key]
}

// gcsKeys returns n keys.
func gcsKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("app/%03d.gz", i)
	}
	return keys
}

func unlimited() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) }

func always(code int) func(string, int) int { return func(string, int) int { return code } }

func TestGCSDeleteBoundedConcurrency(t *testing.T) {
	f, client := newFakeGCS(t, gcsDeleteConcurrency, always(http.StatusNoContent))
	keys := gcsKeys(2 * gcsDeleteConcurrency)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := deleteGCSAttachments(ctx, client, gcsTestBucket, keys, unlimited()); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if n := f.count(k); n != 1 {
			t.Fatalf("key %q got %d calls", k, n)
		}
	}
	if p := f.peak.Load(); p != gcsDeleteConcurrency {
		t.Fatalf("peak in flight = %d, want %d", p, gcsDeleteConcurrency)
	}
}

func TestGCSDeleteNotFoundIsSuccess(t *testing.T) {
	keys := gcsKeys(10)
	f, client := newFakeGCS(t, 0, func(key string, _ int) int {
		if key == keys[2] || key == keys[7] {
			return http.StatusNotFound
		}
		return http.StatusNoContent
	})
	if err := deleteGCSAttachments(context.Background(), client, gcsTestBucket, keys, unlimited()); err != nil {
		t.Fatal(err)
	}
	if n := f.count(keys[2]); n != 1 {
		t.Fatalf("404 key got %d calls, want 1", n)
	}
}

func TestGCSDeleteRetriesTransient503(t *testing.T) {
	keys := gcsKeys(3)
	f, client := newFakeGCS(t, 0, func(key string, call int) int {
		if key == keys[1] && call == 1 {
			return http.StatusServiceUnavailable
		}
		return http.StatusNoContent
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := deleteGCSAttachments(ctx, client, gcsTestBucket, keys, unlimited()); err != nil {
		t.Fatal(err)
	}
	if n := f.count(keys[1]); n != 2 {
		t.Fatalf("retried key got %d calls, want 2", n)
	}
}

func TestGCSDeleteGivesUpAfterMaxAttempts(t *testing.T) {
	keys := gcsKeys(1)
	f, client := newFakeGCS(t, 0, always(http.StatusServiceUnavailable))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	start := time.Now()
	err := deleteGCSAttachments(ctx, client, gcsTestBucket, keys, unlimited())
	t.Logf("always-503 key took %v", time.Since(start))

	if !errors.Is(err, ErrAttachmentDeleteFailure) {
		t.Fatalf("err = %v, want ErrAttachmentDeleteFailure", err)
	}
	want := fmt.Sprintf("1 attachments failed, 0 skipped, first key %q", keys[0])
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %q, want it to contain %q", err, want)
	}
	if n := f.count(keys[0]); n != 5 {
		t.Fatalf("failing key got %d calls, want 5", n)
	}
}

func TestGCSDeleteDecodesSlashKeys(t *testing.T) {
	keys := []string{"dir/sub/file.gz", "a b/c+d.gz"}
	f, client := newFakeGCS(t, 0, always(http.StatusNoContent))
	if err := deleteGCSAttachments(context.Background(), client, gcsTestBucket, keys, unlimited()); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if n := f.count(k); n != 1 {
			t.Fatalf("key %q got %d calls, want 1", k, n)
		}
	}
}

func TestGCSDeleteReturnsOnContextCancel(t *testing.T) {
	// gate never opens: gateAt is above the worker count
	f, client := newFakeGCS(t, 1000, always(http.StatusNoContent))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	n := 2 * gcsDeleteConcurrency
	go func() { done <- deleteGCSAttachments(ctx, client, gcsTestBucket, gcsKeys(n), unlimited()) }()

	for f.inflight.Load() < gcsDeleteConcurrency {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, ErrAttachmentDeleteFailure) {
			t.Fatalf("err = %v, want ErrAttachmentDeleteFailure", err)
		}
		if want := fmt.Sprintf(`0 attachments failed, %d skipped, first key ""`, n); !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %q, want it to contain %q", err, want)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("deleteGCSAttachments hung after cancel")
	}
}

func TestGCSDeleteRateLimited(t *testing.T) {
	f, client := newFakeGCS(t, 0, always(http.StatusNoContent))
	keys := gcsKeys(50)

	start := time.Now()
	if err := deleteGCSAttachments(context.Background(), client, gcsTestBucket, keys, rate.NewLimiter(100, 1)); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 450*time.Millisecond {
		t.Fatalf("elapsed = %v, want >= 450ms", elapsed)
	}
	for _, k := range keys {
		if n := f.count(k); n != 1 {
			t.Fatalf("key %q got %d calls, want 1", k, n)
		}
	}
}

func TestGCSDeleteCancelWhileWaitingOnLimiter(t *testing.T) {
	_, client := newFakeGCS(t, 0, always(http.StatusNoContent))
	limiter := rate.NewLimiter(rate.Every(time.Hour), 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	n := 2 * gcsDeleteConcurrency
	go func() { done <- deleteGCSAttachments(ctx, client, gcsTestBucket, gcsKeys(n), limiter) }()

	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if want := fmt.Sprintf(`0 attachments failed, %d skipped, first key ""`, n-1); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to contain %q", err, want)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("deleteGCSAttachments hung after cancel")
	}
}
