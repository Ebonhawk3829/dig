package slskd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeSlskd mimics slskd's search lifecycle: responses are only served once
// the search has completed, and a PUT stops a running search.
type fakeSlskd struct {
	mu         sync.Mutex
	complete   bool // completes on its own (search finished before deadline)
	stopped    bool
	stopCalls  int
	lagFetches int // empty /responses replies after completion (persist lag)
}

func (f *fakeSlskd) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	done := f.complete || f.stopped
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/v0/searches":
		_, _ = w.Write([]byte(`{"id":"s1","state":"InProgress"}`))
	case r.Method == http.MethodPut && r.URL.Path == "/api/v0/searches/s1":
		f.stopCalls++
		f.stopped = true
	case r.Method == http.MethodGet && r.URL.Path == "/api/v0/searches/s1":
		if done {
			_, _ = w.Write([]byte(`{"id":"s1","state":"Completed, Cancelled","isComplete":true,"responseCount":1,"fileCount":2}`))
		} else {
			_, _ = w.Write([]byte(`{"id":"s1","state":"InProgress","isComplete":false,"responseCount":1,"fileCount":2}`))
		}
	case r.Method == http.MethodGet && r.URL.Path == "/api/v0/searches/s1/responses":
		if !done || f.lagFetches > 0 {
			if done {
				f.lagFetches--
			}
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[{"username":"peer","files":[
			{"filename":"music\\Flyleaf\\Memento Mori\\01.flac","size":1},
			{"filename":"music\\Flyleaf\\Memento Mori\\02.flac","size":1}]}]`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func runFake(t *testing.T, f *fakeSlskd) []UserResponse {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "k")
	rs, err := c.RunSearch(context.Background(), "Flyleaf *emento *ori",
		SearchOptions{TimeoutMS: 1, Grace: 20 * time.Millisecond, PollEvery: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("RunSearch: %v", err)
	}
	return rs
}

// A popular query outlives searchTimeout+grace. Before the fix dig fetched
// responses while slskd still reported InProgress and got nothing back
// (seen live: responses=224 files=4302; received users=0 files=0).
func TestRunSearchStopsOverrunningSearchAndKeepsResponses(t *testing.T) {
	f := &fakeSlskd{}
	rs := runFake(t, f)
	if f.stopCalls != 1 {
		t.Errorf("stop calls = %d, want 1", f.stopCalls)
	}
	if len(rs) != 1 || len(rs[0].Files) != 2 {
		t.Fatalf("got %d users / %v, want 1 user with 2 files", len(rs), rs)
	}
}

func TestRunSearchDoesNotStopCompletedSearch(t *testing.T) {
	f := &fakeSlskd{complete: true}
	rs := runFake(t, f)
	if f.stopCalls != 0 {
		t.Errorf("stop calls = %d, want 0", f.stopCalls)
	}
	if len(rs) != 1 {
		t.Fatalf("got %d users, want 1", len(rs))
	}
}

// slskd reports isComplete before the responses are persisted; the first
// fetch(es) right at completion come back empty (seen live after a stop:
// state="Completed, Cancelled" responses=244; received users=0).
func TestRunSearchRetriesEmptyFetchAfterCompletion(t *testing.T) {
	f := &fakeSlskd{lagFetches: 3}
	rs := runFake(t, f)
	if len(rs) != 1 || len(rs[0].Files) != 2 {
		t.Fatalf("got %d users, want 1 user with 2 files", len(rs))
	}
	if f.lagFetches != 0 {
		t.Errorf("lagFetches left = %d, want 0", f.lagFetches)
	}
}
