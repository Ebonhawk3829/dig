package slskd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func shortRetryBackoff(tb testing.TB) {
	tb.Helper()
	old := enqueueRetryBackoff
	enqueueRetryBackoff = []time.Duration{0, time.Millisecond, time.Millisecond}
	tb.Cleanup(func() { enqueueRetryBackoff = old })
}

// slskd resolves the peer's endpoint inside the enqueue API call and answers
// HTTP 500 when that lookup times out on a congested server link. Enqueue
// must retry such failures instead of surfacing them (the failure aborts the
// batch before anything is queued, so a retry is safe).
func TestEnqueueRetriesTransientEndpointTimeout(t *testing.T) {
	shortRetryBackoff(t)

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			// first two attempts: endpoint lookup timed out server-side
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("The wait timed out after 5000 milliseconds"))
			return
		}
		_, _ = w.Write([]byte(`{"enqueued":["music\\Flyleaf\\01.flac"],"failed":[]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key")
	out, err := c.Enqueue(context.Background(), "somepeer", []EnqueueRequest{
		{Filename: `music\Flyleaf\01.flac`, Size: 1024},
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
	if len(out.Enqueued) != 1 || len(out.Failed) != 0 {
		t.Fatalf("enqueued=%v failed=%v", out.Enqueued, out.Failed)
	}
}

// A client-side 4xx is a real rejection (bad user, auth, filename) — retrying
// must not burn three attempts on it.
func TestEnqueueDoesNotRetryClientErrors(t *testing.T) {
	shortRetryBackoff(t)

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("user not found"))
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key")
	_, err := c.Enqueue(context.Background(), "somepeer", []EnqueueRequest{
		{Filename: `music\Flyleaf\01.flac`, Size: 1024},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1 (4xx must not be retried)", attempts)
	}
	if !strings.Contains(err.Error(), "404") {
		t.Fatalf("error should carry status: %v", err)
	}
}

// A partially successful attempt followed by a transient failure leaves files
// queued; the retry must report "already enqueued" files as enqueued, not
// failed.
func TestEnqueueTreatsAlreadyEnqueuedAsSuccess(t *testing.T) {
	shortRetryBackoff(t)

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("The wait timed out after 5000 milliseconds"))
			return
		}
		_, _ = w.Write([]byte(`{"enqueued":[],"failures":[{"filename":"music\\Flyleaf\\01.flac","message":"File is already enqueued"}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key")
	out, err := c.Enqueue(context.Background(), "somepeer", []EnqueueRequest{
		{Filename: `music\Flyleaf\01.flac`, Size: 1024},
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if len(out.Enqueued) != 1 || len(out.Failed) != 0 {
		t.Fatalf("enqueued=%v failed=%v", out.Enqueued, out.Failed)
	}
}
