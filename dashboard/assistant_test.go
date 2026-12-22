package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNoLegacySetupActions(t *testing.T) {
	a, b := fixture(t, 1)
	a.offline = true
	if a.act(action{Op: "handoff", Consent: true}) == nil {
		t.Fatal("offline attempted handoff")
	}
	a.offline = false
	if a.act(action{Op: "handoff"}) == nil || len(b.orders) > 0 {
		t.Fatal("unexpected handoff")
	}
	if bytes.Equal(instanceProof("a", "first"), instanceProof("b", "first")) || bytes.Equal(instanceProof("a", "first"), instanceProof("a", "second")) {
		t.Fatal("instance not bound to both inputs")
	}
}
func TestSharing(t *testing.T) {
	a, b := fixture(t, 1)
	a.S.Live = false
	path := filepath.Join(a.dir, "assistant", "status.json")
	a.publish()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected access")
	}
	if a.act(action{Op: "other"}) == nil {
		t.Fatal("consent missing")
	}
	must(t, a.act(action{Op: "other", Consent: true}))
	content, e := os.ReadFile(path)
	must(t, e)
	for _, k := range []string{a.token, b.id, "AccountHash", "Receipts", "Margin", "Radar", "CLI", "CapCents", "Key", "AccountLabel", "token", "Client", "/Users/"} {
		if bytes.Contains(content, []byte(k)) {
			t.Fatal("excessive sharing", k)
		}
	}
	var status map[string]any
	must(t, json.Unmarshal(content, &status))
	if status["live"] != false || status["strategy"] != strategyID || status["connected"] != true {
		t.Fatal("bad summary")
	}
	f, e := zip.OpenReader(filepath.Join(a.dir, "assistant", extensionFile))
	must(t, e)
	defer f.Close()
	if len(f.File) != 2 {
		t.Fatal("bundle contents")
	}
	must(t, a.act(action{Op: "unshare"}))
	if _, err := os.Stat(path); !os.IsNotExist(err) || len(b.orders) > 0 || a.S.Sharing {
		t.Fatal("incorrect disconnect")
	}
}
func TestProfit(t *testing.T) {
	a, _ := fixture(t, 1)
	tm := a.clock()
	open := Receipt{At: tm, Order: Order{Client: "ord1", Side: "SELL", Symbol: symbol}, Fill: Fill{Final: true, Price: 80, Quantity: 2}}
	close := Receipt{At: tm.Add(time.Hour), Order: Order{Client: "ord2", Side: "BUY", Symbol: symbol, Close: true}, EntryClient: "ord1", Fill: Fill{Final: true, Price: 78.50, Quantity: 2}}
	a.S.Receipts = []Receipt{open}
	a.S.Trade = &Trade{Entry: open.Order, Held: 2, Phase: "Holding"}
	a.lastMark = markQuote{"ord1", 81, tm}
	_, v := performance(a.S)
	a.mark(v)
	if v == nil || *v.Gross != -20 {
		t.Fatal("wrong open value")
	}
	a.lastMark.At = tm.Add(-2 * time.Minute)
	_, v = performance(a.S)
	a.mark(v)
	if v.Gross != nil {
		t.Fatal("stale mark")
	}
	a.S.Receipts = append(a.S.Receipts, close)
	a.S.Trade = nil
	done, _ := performance(a.S)
	if len(done) != 1 || done[0].Gross != 30 || done[0].AfterFees != nil {
		t.Fatal("unreported costs as net")
	}
	fee := 1.5
	a.S.Receipts[0].Fill.Fee = &fee
	a.S.Receipts[1].Fill.Fee = &fee
	done, _ = performance(a.S)
	if *done[0].AfterFees != 27 {
		t.Fatal("miscount fees")
	}
	a.S.Receipts[1].Fill.Quantity = 1
	if done, _ = performance(a.S); len(done) != 0 {
		t.Fatal("partial shown complete")
	}
}
func TestBuildSpec(t *testing.T) {
	var s struct {
		ID      string `json:"strategy_id"`
		Version string
		Source  string `json:"source_url"`
		Hours   int    `json:"minimum_hours_remaining_after_target_exit"`
	}
	must(t, json.Unmarshal(description, &s))
	if s.ID != strategyID || s.Version != version || s.Source != feedURL || time.Duration(s.Hours)*time.Hour != minExpiry {
		t.Fatal("wrong embedded release")
	}
}
