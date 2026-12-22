package main

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

//go:embed connector/*
var connector embed.FS

const extensionFile = "Jackson-Satellite.mcpb"

var shareErr = errors.New("The read-only connection could not be updated. Check local file access.")

type HistoryItem struct {
	Contract, Side     string
	Quantity           int
	Opened, Closed     time.Time
	Entry, Exit, Gross float64
	Fees, AfterFees    *float64
}
type OpenView struct {
	Entry       float64
	Confirmed   time.Time
	Mark, Gross *float64
	QuoteTime   time.Time
}
type Link struct {
	Sharing              bool
	LastRead             time.Time
	Folder, Node, Script string
}

func dollars(x float64) float64 { return math.Round(x*100) / 100 }

// Only pair the two reconciled orders for one entry ID. Never infer a fill from a signal.
func performance(s *State) ([]HistoryItem, *OpenView) {
	entries := map[string]Receipt{}
	var history []HistoryItem
	for _, r := range s.Receipts {
		if r.Fill.Quantity <= 0 || !r.Fill.Final || !positive(r.Fill.Price) {
			continue
		}
		if !r.Order.Close {
			entries[r.Order.Client] = r
			continue
		}
		e, ok := entries[r.EntryClient]
		if !ok || e.Order.Symbol != r.Order.Symbol || e.Order.Side != opposite(r.Order.Side) || e.Fill.Quantity != r.Fill.Quantity {
			continue
		}
		gross := dollars(float64(signed(e.Order.Side, r.Fill.Quantity)) * 10 * (r.Fill.Price - e.Fill.Price))
		row := HistoryItem{Contract: e.Order.Symbol, Side: e.Order.Side, Quantity: e.Fill.Quantity, Opened: e.At, Closed: r.At, Entry: e.Fill.Price, Exit: r.Fill.Price, Gross: gross}
		if e.Fill.Fee != nil && r.Fill.Fee != nil {
			f := dollars(*e.Fill.Fee + *r.Fill.Fee)
			v := dollars(gross - f)
			row.Fees = &f
			row.AfterFees = &v
		}
		history = append(history, row)
		delete(entries, r.EntryClient)
	}
	for l, r := 0, len(history)-1; l < r; l, r = l+1, r-1 {
		history[l], history[r] = history[r], history[l]
	}
	if s.Trade != nil && s.Trade.Held > 0 {
		if e, ok := entries[s.Trade.Entry.Client]; ok {
			return history, &OpenView{Entry: e.Fill.Price, Confirmed: e.At}
		}
	}
	return history, nil
}

type markQuote struct {
	Client string
	Price  float64
	At     time.Time
}

// An indicative quote for the dashboard never delays a due close or changes order handling.
func (a *App) requestMark() {
	p := a.S.Trade
	b, ok := a.B.(*realBroker)
	if !ok || p == nil || p.Phase != "Holding" || a.S.Flatten || a.offline || p.Exit.Sub(a.clock()) < time.Minute || !a.marking.CompareAndSwap(false, true) {
		return
	}
	id, side, symbol := p.Entry.Client, p.Entry.Side, p.Entry.Symbol
	client := &realBroker{now: b.now, call: b.call}
	go func() {
		defer a.marking.Store(false)
		q, err := client.book(symbol)
		if err != nil {
			return
		}
		price := q.Bids[0].Price.num()
		if side == "SELL" {
			price = q.Asks[0].Price.num()
		}
		if !positive(price) || q.Time.After(client.now().Add(2*time.Second)) || client.now().Sub(q.Time) > 20*time.Second {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.S.Trade == nil || a.S.Trade.Entry.Client != id || a.S.Trade.Phase != "Holding" {
			return
		}
		a.lastMark = markQuote{id, price, q.Time}
		a.publish()
	}()
}
func (a *App) mark(v *OpenView) {
	p, q := a.S.Trade, a.lastMark
	if v == nil || p == nil || p.Phase != "Holding" || p.Entry.Client != q.Client || a.clock().Sub(q.At) > 90*time.Second || !positive(q.Price) {
		return
	}
	gross := dollars(float64(signed(p.Entry.Side, p.Held)) * 10 * (q.Price - v.Entry))
	v.Mark = &q.Price
	v.Gross = &gross
	v.QuoteTime = q.At
}

func extension() ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"manifest.json", "server.cjs"} {
		f, err := z.Create(name)
		if err != nil {
			return nil, err
		}
		data, err := connector.ReadFile("connector/" + name)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(data); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
func (a *App) linkState() Link {
	d := filepath.Join(a.dir, "assistant")
	v := Link{Sharing: a.S.Sharing && !a.offline}
	if v.Sharing {
		v.Folder = d
		v.Node = a.node
		v.Script = filepath.Join(d, "server.cjs")
		if raw, err := os.ReadFile(filepath.Join(d, "last-read")); err == nil && len(raw) == 13 {
			if ms, err := strconv.ParseInt(string(raw), 10, 64); err == nil && ms > 0 && ms <= a.clock().Add(time.Second).UnixMilli() {
				v.LastRead = time.UnixMilli(ms)
			}
		}
	}
	return v
}
func (a *App) setupLink() error {
	if a.offline {
		return shareErr
	}
	folder := filepath.Join(a.dir, "assistant")
	if err := os.MkdirAll(folder, 0700); err != nil {
		return shareErr
	}
	if st, err := os.Lstat(folder); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return shareErr
	}
	bundle, err := extension()
	if err != nil {
		return shareErr
	}
	script, err := connector.ReadFile("connector/server.cjs")
	if err != nil {
		return shareErr
	}
	if !a.S.Sharing && atomicWrite(filepath.Join(folder, "last-read"), []byte("0000000000000")) != nil {
		return shareErr
	}
	path := filepath.Join(folder, extensionFile)
	if atomicWrite(path, bundle) != nil || atomicWrite(filepath.Join(folder, "server.cjs"), script) != nil {
		return shareErr
	}
	a.S.Sharing = true
	a.S.event(a.clock(), "Assistant", "Read-only status sharing enabled. Waiting for a status request.")
	if err = a.save(); err != nil {
		a.S.Sharing = false
		return err
	}
	return nil
}
func (a *App) unlink() error {
	path := filepath.Join(a.dir, "assistant", "status.json")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return shareErr
	}
	a.S.Sharing = false
	a.S.event(a.clock(), "Assistant", "Read-only sharing stopped. The trading schedule is unchanged.")
	return a.save()
}
func launchExtension(path string) {
	switch runtime.GOOS {
	case "darwin":
		if exec.Command("/usr/bin/open", "-a", "Claude", path).Run() != nil {
			_ = exec.Command("/usr/bin/open", "-R", path).Run()
		}
	case "windows":
		_ = exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), "/select,", path).Start()
	default:
		_ = exec.Command("xdg-open", filepath.Dir(path)).Run()
	}
}
func (a *App) writeShared(v Snapshot) error {
	if !v.Link.Sharing {
		return nil
	}
	// Explicit small allowlist. Never export keys, authorisation tokens, account IDs, margin, raw orders or the feed.
	m := map[string]any{"strategy": strategyID, "version": version, "checked_at": v.Now, "live": v.Live, "connected": v.Connected, "offline": false, "has_trade": v.Trade != nil, "next_event": v.Next, "issue": v.Problem, "feed_sync": v.LastSync, "feed_issue": v.FeedError, "decision_week": v.Signal.Week, "decision": v.Signal.Side, "decision_reason": v.Signal.Reason, "fault": v.Fault, "recent_trades": v.Completed[:min(5, len(v.Completed))], "view": v.Open}
	if v.Trade != nil {
		m["order_phase"] = v.Trade.Phase
		m["product"] = v.Trade.Entry.Symbol
		m["confirmed_contracts"] = signed(v.Trade.Entry.Side, v.Trade.Held)
		m["target_exit"] = v.Trade.Exit
	}
	b, err := json.Marshal(m)
	if err != nil {
		return shareErr
	}
	return atomicWrite(filepath.Join(v.Link.Folder, "status.json"), b)
}
