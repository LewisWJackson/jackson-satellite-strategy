package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuidedSetup(t *testing.T) {
	d := t.TempDir()
	token := strings.Repeat("x", 43)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/instance" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected state or broker request")
			return
		}
		w.Write(instanceProof(token, r.Header.Get("X-Instance-Challenge")))
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	if err := os.WriteFile(filepath.Join(d, "session"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	base := setupSnapshot{Strategy: strategyID, Version: version, Checked: time.Now(), Broker: true}
	for _, tc := range []struct {
		want string
		edit func(*setupSnapshot)
	}{
		{"link", func(s *setupSnapshot) {}},
		{"link_existing", func(s *setupSnapshot) { s.Version = "0.1.0" }},
		{"check_node", func(s *setupSnapshot) { s.Broker = false }},
		{"reconnect", func(s *setupSnapshot) { s.Linked = true }},
		{"already_active", func(s *setupSnapshot) { s.Live = true }},
		{"managing_exit", func(s *setupSnapshot) { s.Trade = true }},
		{"check_dashboard", func(s *setupSnapshot) { s.Fault = true }},
		{"review_amount", func(s *setupSnapshot) { s.Connected = true }},
		{"review_schedule", func(s *setupSnapshot) { s.Connected = true; s.Previewed = true }},
		{"", func(s *setupSnapshot) { s.Offline = true }},
		{"", func(s *setupSnapshot) { s.Checked = s.Checked.Add(-time.Hour) }},
		{"", func(s *setupSnapshot) { s.Checked = s.Checked.Add(time.Hour) }},
		{"", func(s *setupSnapshot) { s.Strategy = "other" }},
	} {
		v := base
		tc.edit(&v)
		raw, _ := json.Marshal(v)
		if err := os.WriteFile(filepath.Join(d, "status.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		step, err := nextSetupStep(raw, time.Now())
		if step != tc.want || (err != nil) != (tc.want == "") {
			t.Fatalf("next %q, want %q", step, tc.want)
		}
		n := 0
		local := func(u string) error {
			if u != srv.URL+"/#"+token {
				t.Fatal("incorrect dashboard route")
			}
			n++
			return nil
		}
		settings := func() error {
			if n != 1 {
				t.Fatal("settings launched too early")
			}
			n++
			return nil
		}
		err = guidedSetup(d, addr, false, local, settings)
		if (err != nil) != (tc.want == "") || n != 0 {
			t.Fatal("status must never open a page")
		}
		err = guidedSetup(d, addr, true, local, settings)
		if tc.want == "link" || tc.want == "link_existing" {
			if err != nil || n != 2 {
				t.Fatal("expected two setup requests")
			}
			n = 0
			if guidedSetup(d, addr, true, func(string) error { return errors.New("blocked") }, settings) == nil || n != 0 {
				t.Fatal("failed local launch")
			}
		} else if err == nil || n != 0 {
			t.Fatal("unexpected account setup request")
		}
	}
}
