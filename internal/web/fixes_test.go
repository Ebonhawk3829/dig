package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ebonhawk3829/dig/internal/config"
	"github.com/Ebonhawk3829/dig/internal/slskd"
	"github.com/Ebonhawk3829/dig/internal/store"
)

const pdir = `Music\Rock\Toto IV`

// fake is a slskd with one peer.
type fake struct {
	mu        sync.Mutex
	transfers string // files JSON
	results   string // search responses JSON
	enqReply  string
	deleted   []string
	enqueued  []string
	queries   []string
	calls     int
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	p := r.URL.Path
	switch {
	case p == "/api/v0/transfers/downloads":
		_, _ = fmt.Fprintf(w, `[{"username":"peer","directories":[{"directory":"d","files":[%s]}]}]`, f.transfers)
	case r.Method == "DELETE" && strings.HasPrefix(p, "/api/v0/transfers"):
		f.deleted = append(f.deleted, p[strings.LastIndex(p, "/")+1:])
	case r.Method == "POST" && p == "/api/v0/searches":
		var q slskd.SearchRequest
		_ = json.NewDecoder(r.Body).Decode(&q)
		f.queries = append(f.queries, q.SearchText)
		_, _ = io.WriteString(w, `"s1"`)
	case p == "/api/v0/searches/s1":
		_, _ = io.WriteString(w, `{"id":"s1","isComplete":true}`)
	case p == "/api/v0/searches/s1/responses":
		_, _ = io.WriteString(w, f.results)
	case r.Method == "POST":
		var e []slskd.EnqueueRequest
		_ = json.NewDecoder(r.Body).Decode(&e)
		for _, x := range e {
			f.enqueued = append(f.enqueued, shortFilename(x.Filename))
		}
		_, _ = io.WriteString(w, f.enqReply)
	}
}

func tr(id, name, state string) string {
	b, _ := json.Marshal(map[string]any{"id": id, "filename": pdir + `\` + name, "size": 1, "state": state})
	return string(b)
}
func share(names ...string) string {
	var fs []map[string]any
	for _, n := range names {
		fs = append(fs, map[string]any{"filename": pdir + `\` + n, "size": 1})
	}
	b, _ := json.Marshal([]map[string]any{{"username": "peer", "files": fs}})
	return string(b)
}
func setup(t *testing.T, f *fake, c *store.Cache) *Server {
	t.Helper()
	if f.enqReply == "" {
		f.enqReply = `{"batch":{}}`
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg := config.Config{}
	cfg.Slskd.URL, cfg.Slskd.APIKey, cfg.Slskd.SearchTimeoutMS = srv.URL, "SECRET", 1
	s, err := New(cfg, c)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func form(s *Server, path string, v url.Values, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

var album = url.Values{"username": {"peer"}, "dir": {pdir}, "artist": {"Toto"}, "album": {"Toto IV"}}

func TestRetry(t *testing.T) {
	failedAndLive := tr("ok", "1.flac", "Completed, Succeeded") + "," + tr("bad", "2.flac", "Completed, Errored") + "," + tr("live", "3.flac", "InProgress")
	for _, c := range []struct {
		name, reply      string
		enqueued, erased string
		code             int
	}{
		{"queued", "", "[2.flac]", "[bad]", http.StatusSeeOther},
		{"refused", `{"batch":{},"failures":[{"filename":"Music\\Rock\\Toto IV\\2.flac","message":"File not shared"}]}`, "[2.flac]", "[]", http.StatusOK},
	} {
		f := &fake{transfers: failedAndLive, results: `[]`, enqReply: c.reply}
		s := setup(t, f, testCache(t))
		s.saveDownloadContext("peer", pdir, "Toto", "Toto IV", 10)
		// The button posts names guessed from the path.
		rec := form(s, "/transfers/retry", url.Values{"username": {"peer"}, "dir": {pdir}, "artist": {"Rock"}, "album": {"Toto IV"}})
		if rec.Code != c.code || fmt.Sprint(f.enqueued) != c.enqueued || fmt.Sprint(f.deleted) != c.erased {
			t.Errorf("%s: code %d, queued %v, removed %v", c.name, rec.Code, f.enqueued, f.deleted)
		}
		if g, _ := s.loadDownloadContext("peer", pdir); g.Artist != "Toto" || g.Tracks != 10 {
			t.Errorf("%s: remembered search became %+v", c.name, g)
		}
	}
}

func TestClearLeavesActiveDownloads(t *testing.T) {
	f := &fake{transfers: tr("bad", "1.flac", "Completed, Errored") + "," + tr("live", "2.flac", "InProgress")}
	form(setup(t, f, testCache(t)), "/transfers/clear", album)
	if fmt.Sprint(f.deleted) != "[bad]" {
		t.Errorf("removed %v", f.deleted)
	}
}

func TestDownloadQueuesWhatWasShown(t *testing.T) {
	f := &fake{results: `[]`} // a second search would find nothing
	s := setup(t, f, testCache(t))
	var found []slskd.UserResponse
	if err := json.Unmarshal([]byte(share("1.flac", "cover.jpg")), &found); err != nil {
		t.Fatal(err)
	}
	s.saveCandidates("Toto", "Toto IV", 1, slskd.ScoreCandidates(slskd.GroupResponses(found), "Toto", "Toto IV", 1, slskd.ScoreWeights{}, .7, .5))
	rec := form(s, "/download", album)
	if rec.Code != http.StatusSeeOther || fmt.Sprint(f.enqueued) != "[1.flac cover.jpg]" || len(f.queries) != 0 {
		t.Errorf("code %d, queued %v, searches %v", rec.Code, f.enqueued, f.queries)
	}
}

func TestRefusedFilesAreShown(t *testing.T) {
	for _, c := range []struct {
		share []string
		want  string
		own   bool
	}{
		{[]string{"1.flac"}, "1 of 1 files", false},
		{[]string{"1.flac", "2.flac"}, "The other 1 are downloading", true},
	} {
		cache := testCache(t)
		f := &fake{results: share(c.share...), enqReply: `{"batch":{},"failures":[{"filename":"d\\1.flac","message":"File not shared"}]}`}
		rec := form(setup(t, f, cache), "/download", album)
		if b := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(b, c.want) || !strings.Contains(b, "1.flac: File not shared") {
			t.Errorf("%v: %d %s", c.share, rec.Code, b)
		}
		if own, _ := cache.IsOwn("peer", pdir); own != c.own {
			t.Errorf("%v: marked as dig's = %v", c.share, own)
		}
	}
}

func TestWorksWithoutDatabase(t *testing.T) {
	for _, p := range []string{"/download", "/transfers/retry"} {
		f := &fake{results: share("1.flac"), transfers: tr("a", "1.flac", "Completed, Errored")}
		if rec := form(setup(t, f, nil), p, album); rec.Code != http.StatusSeeOther || len(f.enqueued) != 1 {
			t.Errorf("%s: %d, queued %v", p, rec.Code, f.enqueued)
		}
	}
}

// Turning notifications on reaches the running watcher, and a retry of a
// folder already reported is reported again. No database is involved.
func TestWatcherFollowsSettings(t *testing.T) {
	got := make(chan string, 9)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.Header.Get("X-Title") }))
	defer hook.Close()
	f := &fake{transfers: tr("a", "1.flac", "InProgress")}
	s := setup(t, f, nil)
	state := func(v string) { f.mu.Lock(); f.transfers = tr("a", "1.flac", v); f.mu.Unlock() }
	polls := func(n int) {
		f.mu.Lock()
		want := f.calls + n
		f.mu.Unlock()
		for range 500 {
			time.Sleep(5 * time.Millisecond)
			f.mu.Lock()
			ok := f.calls >= want
			f.mu.Unlock()
			if ok {
				return
			}
		}
		t.Fatal("the watcher stopped")
	}
	watchInterval = 10 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.WatchTransfers(ctx); close(done) }()
	defer func() { stop(); <-done; watchInterval = 5 * time.Second }()
	polls(2)

	cfg := s.now().cfg
	cfg.Notify.URL = hook.URL
	s.live.Store(newClients(cfg, nil))
	for _, v := range []string{"Completed, Errored", "InProgress", "Completed, Succeeded"} {
		state(v)
		polls(3)
		if v == "InProgress" {
			continue
		}
		select {
		case <-got:
		case <-time.After(2 * time.Second):
			t.Fatalf("no notification for %q", v)
		}
	}
}

func TestBlankSettings(t *testing.T) {
	s := setup(t, &fake{}, testCache(t))
	s.base.Notify.URL, s.base.MusicBrainz.UserAgent = "http://env/x", "env"
	form(s, "/settings", url.Values{"notify_url": {"http://n/x"}, "mb_user_agent": {"mine"}})
	form(s, "/settings", url.Values{"search_timeout_ms": {"9000"}}) // absent fields stay
	if c := s.now().cfg; c.Notify.URL != "http://n/x" || c.MusicBrainz.UserAgent != "mine" || c.Slskd.SearchTimeoutMS != 9000 {
		t.Fatalf("saved settings lost: %+v", c)
	}
	form(s, "/settings", url.Values{"notify_url": {""}, "mb_user_agent": {""}, "slskd_api_key": {""}})
	if c := s.now(); c.notify != nil || c.cfg.MusicBrainz.UserAgent != "env" || c.cfg.Slskd.APIKey != "SECRET" {
		t.Errorf("after blanking: %+v", c.cfg)
	}
}

func TestSavedKeyStaysWithItsAddress(t *testing.T) {
	got := make(chan string, 9)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("X-API-Key")
		_, _ = io.WriteString(w, "[]")
	}))
	defer other.Close()
	s := setup(t, &fake{}, testCache(t))
	before := s.now()
	move := url.Values{"slskd_url": {other.URL}, "slskd_api_key": {""}}

	if rec := form(s, "/settings/test?which=slskd", move); !strings.Contains(rec.Body.String(), newAddressNeedsKey) {
		t.Errorf("test: %s", rec.Body)
	}
	if rec := form(s, "/settings", move); rec.Code != http.StatusBadRequest {
		t.Errorf("save: %d", rec.Code)
	}
	if len(got) != 0 {
		t.Fatalf("the new address received %q", <-got)
	}
	move.Set("slskd_api_key", "NEW")
	if rec := form(s, "/settings/test?which=slskd", move); !strings.Contains(rec.Body.String(), `"ok"`) || <-got != "NEW" {
		t.Errorf("test with its own key: %s", rec.Body)
	}
	if s.now() != before {
		t.Error("testing a connection changed the one in use")
	}
	if rec := form(s, "/settings", move); rec.Code != http.StatusOK || s.now().cfg.Slskd.URL != other.URL {
		t.Errorf("save with its own key: %d", rec.Code)
	}
}

func TestOtherWebsitesCannotAct(t *testing.T) {
	s := setup(t, &fake{}, testCache(t))
	for origin, code := range map[string]int{"https://evil.example": http.StatusForbidden, "http://example.com": http.StatusSeeOther, "": http.StatusSeeOther} {
		var hdr []string
		if origin != "" {
			hdr = []string{"Origin", origin}
		}
		if rec := form(s, "/transfers/clear", album, hdr...); rec.Code != code {
			t.Errorf("origin %q: %d, want %d", origin, rec.Code, code)
		}
	}
}

// Meaningful under -race.
func TestSettingsSavedWhileBusy(t *testing.T) {
	s := setup(t, &fake{}, testCache(t))
	h := s.Handler()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { form(s, "/settings", url.Values{"mb_user_agent": {"x"}}) })
		wg.Go(func() { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/transfers", nil)) })
	}
	wg.Wait()
}
