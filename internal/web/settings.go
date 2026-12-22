package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Ebonhawk3829/dig/internal/config"
	"github.com/Ebonhawk3829/dig/internal/notify"
)

const newAddressNeedsKey = "enter the API key again for the new slskd address"

// settingsView is the editable settings model. Fields map to config keys but
// are persisted as UI overrides in SQLite; env/YAML remain the base layer.
// Secrets are write-only: the API key and password fields render blank and
// are only updated when non-empty values are submitted.
type settingsView struct {
	// slskd
	SlskdURL    string
	SlskdAPIKey string // write-only
	// metadata
	MBBaseURL   string
	MBUserAgent string
	// notifications
	NotifyURL string
	// behaviour
	SearchTimeoutMS int
	// status flags (read-only, for the page)
	HasAPIKey   bool
	NotifyOn    bool
	Saved       bool
	TestResults map[string]string
}

// currentSettings is the settings page's view of what is in use.
func (s *Server) currentSettings() settingsView {
	cfg := s.now().cfg
	return settingsView{
		SlskdURL:        cfg.Slskd.URL,
		MBBaseURL:       cfg.MusicBrainz.BaseURL,
		MBUserAgent:     cfg.MusicBrainz.UserAgent,
		NotifyURL:       cfg.Notify.URL,
		SearchTimeoutMS: cfg.Slskd.SearchTimeoutMS,
		HasAPIKey:       cfg.Slskd.APIKey != "",
		NotifyOn:        cfg.Notify.URL != "",
	}
}

// overrides returns the settings saved from the UI.
func (s *Server) overrides() map[string]string {
	m := map[string]string{}
	if s.cache != nil {
		_, _ = s.cache.GetSetting("overrides", &m)
	}
	return m
}

// withOverrides puts UI settings on top of the file and environment ones.
func withOverrides(cfg config.Config, m map[string]string) config.Config {
	for key, field := range map[string]*string{
		"slskd_url":     &cfg.Slskd.URL,
		"slskd_api_key": &cfg.Slskd.APIKey,
		"mb_base_url":   &cfg.MusicBrainz.BaseURL,
		"mb_user_agent": &cfg.MusicBrainz.UserAgent,
	} {
		if m[key] != "" {
			*field = m[key]
		}
	}
	// Saved blank means off, even when the environment sets an address.
	if v, ok := m["notify_url"]; ok {
		cfg.Notify.URL = v
	}
	if n := atoiSafe(m["search_timeout_ms"]); n > 0 {
		cfg.Slskd.SearchTimeoutMS = n
	}
	return cfg
}

// submitted applies a settings form to the saved overrides. A blank field goes
// back to the default, except the API key, which is never shown and so is kept.
// Fields missing from the form are left as they were.
func (s *Server) submitted(r *http.Request, m map[string]string) {
	_ = r.FormValue("") // parse either kind of form
	for _, key := range []string{"slskd_url", "slskd_api_key", "mb_base_url", "mb_user_agent", "notify_url", "search_timeout_ms"} {
		if !r.Form.Has(key) {
			continue
		}
		val := strings.TrimSpace(r.FormValue(key))
		switch {
		case val == "" && key == "slskd_api_key":
		case val == "" && key == "notify_url" && s.base.Notify.URL != "":
			m[key] = ""
		case val == "":
			delete(m, key)
		case key == "search_timeout_ms" && atoiSafe(val) == 0:
		default:
			m[key] = val
		}
	}
}

// movesKey reports whether a form would send the saved API key to an address
// it was not entered for.
func (s *Server) movesKey(r *http.Request, next config.Config) bool {
	cur := s.now().cfg.Slskd
	addr := func(u string) string { return strings.TrimRight(u, "/") }
	return cur.APIKey != "" && strings.TrimSpace(r.FormValue("slskd_api_key")) == "" &&
		addr(next.Slskd.URL) != addr(cur.URL) &&
		(next.Slskd.URL != s.base.Slskd.URL || next.Slskd.APIKey != s.base.Slskd.APIKey)
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
		if n > 1_000_000 {
			return 0
		}
	}
	return n
}

// rebuildClients puts the saved settings into use.
func (s *Server) rebuildClients() {
	s.live.Store(newClients(withOverrides(s.base, s.overrides()), s.cache))
}

// ---- handlers ----

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	v := s.currentSettings()
	s.render(w, "settings.html", v)
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	if s.cache == nil {
		s.render(w, "error.html", map[string]string{
			"Error": "Settings require the database (DIG_DB_PATH). Start dig with a database to use the settings UI.",
		})
		return
	}

	s.saving.Lock()
	defer s.saving.Unlock()
	m := s.overrides()
	s.submitted(r, m)
	if s.movesKey(r, withOverrides(s.base, m)) {
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, "error.html", map[string]string{"Error": newAddressNeedsKey})
		return
	}

	if err := s.cache.SetSetting("overrides", m); err != nil {
		s.render(w, "error.html", map[string]string{"Error": err.Error()})
		return
	}

	s.rebuildClients()

	v := s.currentSettings()
	v.Saved = true
	s.render(w, "settings.html", v)
}

// handleSettingsTest probes one dependency and returns a short status line.
// POST /settings/test?which=slskd|musicbrainz|notify
func (s *Server) handleSettingsTest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	// Test the values in the form without putting them into use.
	which := r.URL.Query().Get("which")
	m := s.overrides()
	s.submitted(r, m)
	cfg := withOverrides(s.base, m)
	c := newClients(cfg, s.cache)

	var status string
	switch which {
	case "slskd":
		if s.movesKey(r, cfg) {
			status = "fail: " + newAddressNeedsKey
		} else if _, err := c.client.GetDownloads(ctx); err != nil {
			status = "fail: " + shortErr(err)
		} else {
			status = "ok"
		}
	case "musicbrainz":
		if err := c.mb.Ping(ctx); err != nil {
			status = "fail: " + shortErr(err)
		} else {
			status = "ok"
		}
	case "notify":
		if c.notify == nil {
			status = "not configured"
		} else {
			c.notify.Send(notify.Event{State: "test", Detail: "sent from dig settings"})
			status = "sent — check your notification endpoint"
		}
	default:
		http.Error(w, `{"error":"unknown which"}`, http.StatusBadRequest)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"which": which, "status": status})
}

func shortErr(err error) string {
	msg := err.Error()
	if len(msg) > 120 {
		msg = msg[:120] + "…"
	}
	return msg
}
