package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func when(v string) time.Time {
	t, e := time.ParseInLocation("2006-01-02 15:04:05", v, ny)
	if e != nil {
		panic(e)
	}
	return t
}

const symbol = "NOL-19JAN27-CDE"

func instant() time.Time { return when("2026-12-14 09:30:00") }
func readings(t time.Time, delta float64) []Observation {
	cut := monday(t)
	return []Observation{{cut.AddDate(0, 0, -16), cut.AddDate(0, 0, -12), cut.AddDate(0, 0, -11), 11}, {cut.AddDate(0, 0, -4), cut.AddDate(0, 0, -3), cut.AddDate(0, 0, -2), 11 + delta}}
}
func TestSignals(t *testing.T) {
	now := instant()
	for _, tc := range []struct {
		label, side string
		delta       float64
		edit        func([]Observation)
	}{
		{"draw", "BUY", -2, nil}, {"build", "SELL", 2, nil}, {"equal", "", 0, nil},
		{"late", "", 2, func(r []Observation) { r[1].Received = monday(now) }},
		{"vendor late", "", 2, func(r []Observation) { r[1].Available = monday(now) }},
		{"stale", "", 2, func(r []Observation) { r[1].Captured = monday(now).AddDate(0, 0, -11) }},
		{"spacing", "", 2, func(r []Observation) { r[1].Captured = r[0].Captured.AddDate(0, 0, 16) }},
		{"after Friday", "", 2, func(r []Observation) { r[1].Captured = monday(now).AddDate(0, 0, -3).Add(8 * time.Hour) }},
	} {
		t.Run(tc.label, func(t *testing.T) {
			r := readings(now, tc.delta)
			if tc.edit != nil {
				tc.edit(r)
			}
			if d := decide(r, now); d.Side != tc.side {
				t.Fatal(d)
			}
		})
	}
}
func TestFeed(t *testing.T) {
	b := []byte("acq_time,available_at,kbbl\n2026-11-29T00:00:00Z,2026-11-29T08:00:00Z,3\n2026-12-11T00:00:00Z,2026-12-11T08:00:00Z,2\n")
	s := new(State)
	cut := monday(instant())
	if err := s.ingest(cut.Add(-time.Hour), b, nil); err != nil {
		t.Fatal(err)
	}
	s.ingest(cut.Add(-time.Minute), b, nil)
	if len(s.Radar) != 2 {
		t.Fatal("duplicate observations")
	}
	s.ingest(cut.Add(time.Minute), []byte(strings.ReplaceAll(string(b), ",2\n", ",4\n")), nil)
	s.decideWeek(instant())
	if len(s.Radar) != 3 || s.Signal.Side != "BUY" {
		t.Fatal("revision leaked", s.Signal)
	}
	if s.ingest(instant(), []byte(strings.ReplaceAll(string(b), ",2\n", ",NaN\n")), nil) == nil {
		t.Fatal("accepted NaN")
	}
	if s.ingest(instant(), []byte("html"), nil) == nil {
		t.Fatal("accepted invalid feed")
	}
	if s.ingest(instant(), append(b, []byte(strings.Split(string(b), "\n")[2])...), nil) == nil {
		t.Fatal("accepted duplicate")
	}
	if len(s.Radar) != 3 {
		t.Fatal("corrupted history")
	}
}
func TestSchedule(t *testing.T) {
	if schedule(when("2026-03-09 09:30:00")).Entry.UTC().Hour() != 13 || schedule(instant()).Entry.UTC().Hour() != 14 {
		t.Fatal("New York daylight time")
	}
	if schedule(when("2026-05-25 09:30:00")).Reason == "" {
		t.Fatal("US holiday")
	}
	if schedule(when("2024-12-23 12:00:00")).Exit.Hour() != 13 {
		t.Fatal("half day")
	}
	s := State{Radar: readings(instant(), 3)}
	s.decideWeek(instant())
	if s.Signal.Side != "" {
		t.Fatal("no sync at cutoff")
	}
}

type stub struct {
	now       time.Time
	id        string
	margin    float64
	orders    []Order
	sendsFail bool
	pos       int
	pending   bool
	qty       int
	cancels   int
	busy      bool
}

func (b *stub) Identity() (string, error) { return b.id, nil }
func (b *stub) Account() (string, float64, error) {
	if b.margin < 0 {
		return "", 0, errFunds
	}
	return b.id, b.margin, nil
}
func (b *stub) Plan(cap int64, side string, exit time.Time) (Plan, error) {
	return Plan{Contract: symbol, Side: side, At: b.now, Expiry: when("2027-01-19 14:30:00"), Quantity: 2, LimitCents: 6000, Exposure: 1200, Margin: 400, Fee: 4, Available: b.margin}, nil
}
func (b *stub) Position(string) (int, error) { return b.pos, nil }
func (b *stub) ClearOrders(string) error {
	if b.busy {
		return errOther
	}
	return nil
}
func (b *stub) Cancel(Order) error { b.cancels++; return nil }
func (b *stub) Send(o Order) (string, error) {
	b.orders = append(b.orders, o)
	if b.sendsFail {
		return "", errors.New("timeout")
	}
	return fmt.Sprintf("stub-%d", len(b.orders)), nil
}
func (b *stub) Inspect(o Order) (Fill, error) {
	if b.pending {
		return Fill{Status: "OPEN"}, nil
	}
	n := min(o.Quantity, b.qty)
	status := "FILLED"
	if n < o.Quantity {
		status = "CANCELLED"
	}
	return Fill{Status: status, Quantity: n, Price: 60, Final: true}, nil
}
func fixture(t *testing.T, delta float64) (*App, *stub) {
	b := &stub{now: instant(), id: "account-check", qty: 2, margin: 900}
	s := &State{Schema: 1, Radar: readings(b.now, delta), LastSync: b.now.Add(-time.Minute), LastAttempt: b.now, Syncs: []time.Time{monday(b.now).Add(-time.Minute)}, AccountHash: b.id, CapCents: 150000, EnabledAt: b.now.Add(-time.Hour), Live: true}
	a := &App{dir: t.TempDir(), clock: func() time.Time { return b.now }, addr: address, token: strings.Repeat("x", 43)}
	a.Engine = Engine{S: s, B: b, Now: a.clock, Save: func() error { return persist(a.dir, a.S) }}
	return a, b
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func restart(t *testing.T, a *App) { s, e := loadState(a.dir); must(t, e); a.S = s }
func TestWeeklyRoundTrip(t *testing.T) {
	for _, delta := range []float64{-3, 4} {
		a, b := fixture(t, delta)
		must(t, a.tick())
		restart(t, a)
		if len(b.orders) != 1 || b.orders[0].Side != map[bool]string{false: "BUY", true: "SELL"}[delta > 0] {
			t.Fatal("entry", b.orders)
		}
		b.pos = signed(b.orders[0].Side, 2)
		must(t, a.tick())
		restart(t, a)
		if a.S.Trade.Held != 2 || len(a.S.Receipts) != 1 {
			t.Fatal("position lost")
		}
		b.now = a.S.Signal.Exit.Add(-time.Second)
		must(t, a.tick())
		if len(b.orders) != 1 {
			t.Fatal("early exit")
		}
		b.margin = -1
		a.S.FeedError = "feed unavailable"
		b.now = a.S.Signal.Exit
		must(t, a.tick())
		restart(t, a)
		if len(b.orders) != 2 || !b.orders[1].Close || b.orders[1].Side == b.orders[0].Side {
			t.Fatal("exit")
		}
		b.pos = 0
		must(t, a.tick())
		must(t, a.tick())
		if a.S.Trade != nil || len(a.S.Receipts) != 2 || len(b.orders) != 2 {
			t.Fatal("reconciliation")
		}
	}
}
func TestNeverEnter(t *testing.T) {
	for _, v := range []string{"off", "missed", "late start", "equal", "stale", "bad feed", "other account", "foreign position", "open order", "low margin", "exposure", "disk error", "clock rollback"} {
		t.Run(v, func(t *testing.T) {
			a, b := fixture(t, -3)
			switch v {
			case "off":
				a.S.Live = false
			case "missed":
				b.now = b.now.Add(time.Minute)
			case "late start":
				a.S.EnabledAt = b.now
			case "equal":
				a.S.Radar = readings(b.now, 0)
			case "stale":
				a.S.LastSync = b.now.Add(-3 * time.Hour)
			case "bad feed":
				a.S.FeedError = "unavailable"
			case "other account":
				b.id = "wrong"
			case "foreign position":
				b.pos = 1
			case "open order":
				b.busy = true
			case "low margin":
				b.margin = 400
			case "exposure":
				a.S.CapCents = 119999
			case "disk error":
				a.Save = func() error { return errors.New("disk") }
			case "clock rollback":
				a.S.Decided = "2026-12-21"
			}
			_ = a.tick()
			_ = a.tick()
			if len(b.orders) != 0 {
				t.Fatal(b.orders)
			}
		})
	}
}
func TestUnknownEntryAndRecovery(t *testing.T) {
	a, b := fixture(t, -1)
	b.sendsFail = true
	_ = a.tick()
	restart(t, a)
	_ = a.tick()
	if a.S.Live || len(b.orders) != 1 || a.S.Trade.Phase != "Check Coinbase" {
		t.Fatal("unsafe retry")
	}
	x := action{Op: "reconcile", Consent: true}
	if a.act(x) == nil {
		t.Fatal("late acknowledgement")
	}
	b.now = b.now.Add(time.Hour)
	b.pos = 1
	if a.act(x) == nil {
		t.Fatal("still open")
	}
	b.pos = 0
	must(t, a.act(x))
	if a.S.Live || a.S.Trade != nil {
		t.Fatal("manual verification")
	}
}
func TestCrashDuringSend(t *testing.T) {
	a, b := fixture(t, 1)
	must(t, a.tick())
	a.S.Trade.Entry.ID = ""
	must(t, a.save())
	restart(t, a)
	_ = a.tick()
	if a.S.Live || len(b.orders) != 1 {
		t.Fatal("resent")
	}
}
func TestStopAndPartial(t *testing.T) {
	a, b := fixture(t, 1)
	must(t, a.tick())
	b.pending = true
	must(t, a.act(action{Op: "close"}))
	_ = a.tick()
	if b.cancels != 1 {
		t.Fatal("unfilled remainder")
	}
	b.pending = false
	b.qty = 1
	b.pos = -1
	must(t, a.tick())
	if len(b.orders) != 2 || !b.orders[1].Close || b.orders[1].Quantity != 1 {
		t.Fatal("close must match partial")
	}
	b.pos = 0
	must(t, a.tick())
	if a.S.Live || a.S.Trade != nil {
		t.Fatal("final state")
	}
}
func TestStopKeepsExit(t *testing.T) {
	a, b := fixture(t, 1)
	must(t, a.tick())
	b.pos = -2
	must(t, a.act(action{Op: "stop"}))
	must(t, a.tick())
	if a.S.Live || len(b.orders) != 1 {
		t.Fatal("stop did not preserve exit")
	}
	b.now = a.S.Signal.Exit.Add(25 * time.Minute)
	must(t, a.tick())
	if len(b.orders) != 2 || !b.orders[1].Close {
		t.Fatal("missed late exit")
	}
	b.qty = 1
	b.pos = -1
	_ = a.tick()
	_ = a.tick()
	if len(b.orders) != 2 || a.S.Trade.Held != 1 || a.S.Trade.Phase != "Check Coinbase" {
		t.Fatal("exit mismatch")
	}
}
func TestDisputedPosition(t *testing.T) {
	a, b := fixture(t, -1)
	must(t, a.tick())
	b.pos = 2
	must(t, a.tick())
	b.pos = 3
	b.now = a.S.Signal.Exit
	_ = a.tick()
	if len(b.orders) != 1 || a.S.Live || a.S.Trade.Phase != "Check Coinbase" {
		t.Fatal("changed position")
	}
}
func TestUnfilled(t *testing.T) {
	a, b := fixture(t, 1)
	must(t, a.tick())
	b.qty = 0
	must(t, a.tick())
	must(t, a.tick())
	if len(b.orders) != 1 || a.S.Trade != nil {
		t.Fatal("duplicate entry")
	}
}
func TestSwitchOn(t *testing.T) {
	a, b := fixture(t, 1)
	a.S.Live = false
	b.now = b.now.Add(-time.Minute)
	must(t, a.act(action{Op: "review", Amount: "1500"}))
	if len(b.orders) > 0 || a.S.Live {
		t.Fatal("preview sent order")
	}
	if a.act(action{Op: "start", Amount: "1500"}) == nil {
		t.Fatal("missing consent")
	}
	if a.act(action{Op: "start", Amount: "1800", Consent: true}) == nil {
		t.Fatal("changed amount")
	}
	must(t, a.act(action{Op: "start", Amount: "1500", Consent: true}))
	a.step()
	if !a.S.Live || len(b.orders) > 0 {
		t.Fatal("a switch is not an entry")
	}
	b.now = instant()
	a.step()
	if len(b.orders) != 1 {
		t.Fatal("scheduler missed Monday")
	}
}
func TestCorruption(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "state.json"), []byte("{"), 0600))
	if _, e := loadState(dir); e == nil {
		t.Fatal("silently cleared ledger")
	}
}
func TestHTTPGuard(t *testing.T) {
	a, b := fixture(t, 1)
	a.publish()
	a.offline = true
	for _, tc := range []struct {
		path, host, token, origin string
		want                      int
	}{
		{"/api/state", address, "", "", 403}, {"/api/state", "other.local", a.token, "", 403}, {"/api/state", address, a.token, "", 200},
		{"/api/action", address, a.token, "https://other.local", 403}, {"/api/action", address, a.token, "http://" + address, 409}} {
		method := "GET"
		if tc.path == "/api/action" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "http://"+tc.host+tc.path, strings.NewReader(`{"Op":"start"}`))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.serve(w, req)
		if w.Code != tc.want {
			t.Fatal(tc.path, w.Code)
		}
		if strings.Contains(w.Body.String(), a.token) || len(b.orders) != 0 {
			t.Fatal("unexpected disclosure or broker action")
		}
	}
}
func TestIndependentInputs(t *testing.T) {
	path := os.Getenv("JACKSON_FEED_TEST")
	if path == "" {
		t.Skip("optional local public feed sample")
	}
	raw, err := os.ReadFile(path)
	must(t, err)
	r, err := parseFeed(raw, time.Now())
	must(t, err)
	t.Logf("accepted %d observations, newest capture %s", len(r), r[len(r)-1].Captured)
	j, err := json.Marshal(r)
	must(t, err)
	if len(j) == 0 {
		t.Fatal("empty")
	}
}
