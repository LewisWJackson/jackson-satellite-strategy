package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Plan struct {
	Contract                                             string
	Expiry                                               time.Time
	Quantity                                             int
	Price, Exposure, Margin, Available, Fee, Liquidation float64
	Side                                                 string
	At                                                   time.Time
	LimitCents                                           int64
}
type Fill struct {
	Status   string
	Quantity int
	Price    float64
	Final    bool
	Fee      *float64
}
type Order struct {
	ID, Client, Symbol, Side string
	Quantity                 int
	Close                    bool
	LimitCents               int64
	Deadline                 time.Time
}
type Broker interface {
	Identity() (string, error)
	Account() (string, float64, error)
	Plan(capCents int64, side string, exit time.Time) (Plan, error)
	Position(symbol string) (int, error)
	ClearOrders(symbol string) error
	Send(Order) (string, error)
	Inspect(Order) (Fill, error)
	Cancel(Order) error
}
type Event struct {
	At            time.Time
	Kind, Message string
}
type Trade struct {
	Week    string
	Exit    time.Time
	Entry   Order
	Closing *Order
	Held    int
	Phase   string
}
type Receipt struct {
	At          time.Time
	Order       Order
	Fill        Fill
	EntryClient string
}
type State struct {
	Schema                         int
	Live, Flatten                  bool
	Sharing                        bool
	EnabledAt                      time.Time
	AccountHash                    string
	CapCents                       int64
	Signal                         Signal
	Decided                        string
	Trade                          *Trade
	Events                         []Event
	Receipts                       []Receipt
	Radar                          []Observation
	LastSync, LastAttempt          time.Time
	Syncs                          []time.Time
	FeedError, FeedDigest, Problem string
}

func (s *State) event(t time.Time, k, m string) {
	s.Events = append([]Event{{t.UTC(), k, m}}, s.Events...)
	if len(s.Events) > 300 {
		s.Events = s.Events[:300]
	}
}
func (s *State) ingest(t time.Time, b []byte, err error) error {
	s.LastAttempt = t
	var rows []Observation
	if err == nil {
		rows, err = parseFeed(b, t)
	}
	if err == nil && !s.LastSync.IsZero() && t.Before(s.LastSync) {
		err = errors.New("Computer clock moved backwards. Check system time.")
	}
	if err == nil {
		prev := asOf(s.Radar, t)
		if len(prev) > 0 && rows[len(rows)-1].Captured.Before(prev[len(prev)-1].Captured) {
			err = errors.New("Radar source moved backwards. Previous readings retained.")
		}
	}
	if err != nil {
		if s.FeedError != err.Error() {
			s.event(t, "Radar", err.Error())
		}
		s.FeedError = err.Error()
		return err
	}
	prev := len(s.Radar)
	s.Radar = mergeRadar(s.Radar, rows)
	if prev != len(s.Radar) || s.FeedError != "" {
		s.event(t, "Radar", fmt.Sprintf("Received %d new or revised readings.", len(s.Radar)-prev))
	}
	s.FeedDigest = digest(b)
	s.FeedError = ""
	s.LastSync = t
	if len(s.Syncs) == 0 || t.Sub(s.Syncs[len(s.Syncs)-1]) >= time.Minute {
		s.Syncs = append(s.Syncs, t)
	}
	if len(s.Syncs) > 512 {
		s.Syncs = s.Syncs[len(s.Syncs)-512:]
	}
	return nil
}
func (s *State) decideWeek(t time.Time) {
	if s.Signal.Week == schedule(t).Week {
		return
	}
	sig := decide(s.Radar, t)
	if sig.Side != "" {
		fresh := false
		for _, at := range s.Syncs {
			if at.Before(sig.Cutoff) && sig.Cutoff.Sub(at) <= maxSyncAge {
				fresh = true
			}
		}
		if !fresh {
			sig.Side = ""
			sig.Reason = "No successful radar sync in the two hours before cutoff."
		}
	}
	s.Signal = sig
	s.event(t, "Decision", sig.Reason)
}
func atomicWrite(path string, data []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	if er := f.Close(); e == nil {
		e = er
	}
	if e == nil {
		e = os.Rename(name, path)
	}
	if e == nil {
		if dir, err := os.Open(filepath.Dir(path)); err == nil {
			_ = dir.Sync()
			dir.Close()
		}
	}
	return e
}
func persist(dir string, s *State) error {
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	return atomicWrite(filepath.Join(dir, "state.json"), b)
}
func loadState(dir string) (*State, error) {
	s := &State{Schema: 1}
	b, e := os.ReadFile(filepath.Join(dir, "state.json"))
	if os.IsNotExist(e) {
		return s, nil
	}
	if e != nil || json.Unmarshal(b, s) != nil || s.Schema != 1 || s.Live && (s.CapCents <= 0 || s.EnabledAt.IsZero() || s.AccountHash == "") {
		return nil, errors.New("Cannot read strategy state. Check existing positions before recovery.")
	}
	return s, nil
}

type Engine struct {
	S     *State
	B     Broker
	Save  func() error
	Now   func() time.Time
	Fault bool
}

func (e *Engine) save() error {
	if e.Fault || e.Save() != nil {
		e.Fault = true
		e.S.Live = false
		e.S.Problem = "Could not save order state. Check Coinbase immediately. No more orders will be sent."
		return errors.New(e.S.Problem)
	}
	return nil
}
func (e *Engine) problem(err error) error {
	msg := err.Error()
	if e.S.Problem != msg {
		e.S.Problem = msg
		e.S.event(e.Now(), "Attention", msg)
		if x := e.save(); x != nil {
			return x
		}
	}
	return err
}
func (e *Engine) clear() error {
	if e.S.Problem != "" {
		e.S.Problem = ""
		e.S.event(e.Now(), "Recovery", "Account and order checks resumed.")
		return e.save()
	}
	return nil
}
func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
func (e *Engine) match() error {
	if e.B == nil {
		return errors.New("Coinbase connection unavailable. Check open positions.")
	}
	id, _, err := e.B.Account()
	if err != nil {
		return err
	}
	if e.S.AccountHash == "" || id != e.S.AccountHash {
		return errors.New("Connected portfolio changed. Check Coinbase.")
	}
	return nil
}
func opposite(side string) string {
	if side == "BUY" {
		return "SELL"
	}
	return "BUY"
}
func signed(side string, q int) int {
	if side == "BUY" {
		return q
	}
	return -q
}
func (e *Engine) tick() error {
	s := e.S
	t := e.Now()
	if e.Fault {
		return errors.New(s.Problem)
	}
	if s.Trade != nil {
		return e.manage()
	}
	if s.Signal.Week != schedule(t).Week {
		s.decideWeek(t)
		if err := e.save(); err != nil {
			return err
		}
	}
	d := s.Signal
	if !s.Live || s.Decided >= d.Week || t.Before(d.Entry) {
		return nil
	}
	if d.Side == "" || !s.EnabledAt.Before(d.Entry) || !t.Before(d.Entry.Add(entryWindow)) {
		s.Decided = d.Week
		reason := d.Reason
		if d.Side != "" {
			reason = "The Monday window has passed. No late entry."
		}
		s.event(t, "Skipped", reason)
		return e.save()
	}
	// Mark this week before any broker call. A failure or restart cannot create a second entry.
	s.Decided = d.Week
	if err := e.save(); err != nil {
		return err
	}
	if s.LastSync.After(t) || t.Sub(s.LastSync) > maxSyncAge || s.FeedError != "" {
		return e.problem(errors.New("Skipped entry. Radar sync is unavailable or stale."))
	}
	if err := e.match(); err != nil {
		return e.problem(err)
	}
	plan, err := e.B.Plan(s.CapCents, d.Side, d.Exit)
	if err != nil {
		return e.problem(err)
	}
	if err = validatePlan(plan, s.CapCents, d.Side, d.Exit, e.Now()); err != nil {
		return e.problem(err)
	}
	// Reject pre-existing positions and orders. Never use a net account position as evidence of our own fill.
	pos, err := e.B.Position(plan.Contract)
	if err != nil {
		return e.problem(err)
	}
	if pos != 0 {
		return e.problem(errors.New("Existing NOL position. Entry skipped."))
	}
	if err = e.B.ClearOrders(plan.Contract); err != nil {
		return e.problem(err)
	}
	deadline := d.Entry.Add(entryWindow)
	if !e.Now().Before(deadline.Add(-5*time.Second)) || e.Now().Sub(plan.At) > 20*time.Second {
		return e.problem(errors.New("Entry window or quote expired before submission."))
	}
	order := Order{Client: uuid(), Symbol: plan.Contract, Side: d.Side, Quantity: plan.Quantity, LimitCents: plan.LimitCents, Deadline: deadline}
	s.Trade = &Trade{Week: d.Week, Exit: d.Exit, Entry: order, Phase: "Opening"}
	return e.submit()
}
func validatePlan(p Plan, cap int64, side string, exit, now time.Time) error {
	if !validID(p.Contract) || p.Side != side || (side != "BUY" && side != "SELL") || p.Expiry.Before(exit.Add(minExpiry)) || p.At.After(now) || now.Sub(p.At) > 30*time.Second ||
		p.Quantity < 1 || p.Quantity > 100000 || cap <= 0 || p.LimitCents <= 0 || p.LimitCents > cap/10/int64(p.Quantity) || !positive(p.Exposure) || p.Exposure > float64(cap)/100 ||
		!positive(p.Margin) || !positive(p.Available) || p.Fee < 0 || math.IsNaN(p.Fee) || p.Margin+p.Fee > p.Available {
		return errors.New("The contract, price, overnight funds or exposure limit no longer fits.")
	}
	return nil
}
func (e *Engine) submit() error {
	s := e.S
	tr := s.Trade
	ord := &tr.Entry
	if tr.Closing != nil {
		ord = tr.Closing
	}
	s.event(e.Now(), "Order", fmt.Sprintf("%s %d × %s requested. Awaiting exchange confirmation.", ord.Side, ord.Quantity, ord.Symbol))
	// Durable intent precedes dispatch. No automatic resend on ambiguous results.
	if err := e.save(); err != nil {
		return err
	}
	id, err := e.B.Send(*ord)
	if err != nil || !safeID(id) {
		s.Live = false
		tr.Phase = "Check Coinbase"
		return e.problem(errors.New("Order response uncertain. Check orders and positions in Coinbase. No automatic retry."))
	}
	ord.ID = id
	s.Problem = ""
	return e.save()
}
func (e *Engine) finish(message string) error {
	s := e.S
	s.Trade = nil
	s.Flatten = false
	s.Problem = ""
	s.event(e.Now(), "Reconciled", message)
	return e.save()
}
func (e *Engine) dispute(message string) error {
	s := e.S
	s.Live = false
	s.Trade.Phase = "Check Coinbase"
	return e.problem(errors.New(message))
}
func (e *Engine) manage() error {
	s := e.S
	p := s.Trade
	now := e.Now()
	if p.Phase == "Check Coinbase" {
		return errors.New(s.Problem)
	}
	if e.B == nil {
		return e.problem(errors.New("Account disconnected. Check your position in Coinbase."))
	}
	identity, err := e.B.Identity()
	if err != nil {
		return e.problem(err)
	}
	if identity == "" || identity != s.AccountHash {
		return e.dispute("Account identity changed. Check your position in Coinbase.")
	}
	if p.Phase == "Opening" || p.Phase == "Closing" {
		ord := p.Entry
		if p.Closing != nil {
			ord = *p.Closing
		}
		if ord.ID == "" {
			return e.dispute("Interrupted during order submission. Check Coinbase before recovery.")
		}
		fill, err := e.B.Inspect(ord)
		if err != nil {
			return e.problem(err)
		}
		if fill.Quantity > ord.Quantity || fill.Quantity < 0 {
			return e.dispute("Unexpected fill size. Check Coinbase.")
		}
		if !fill.Final {
			if !ord.Close && (s.Flatten || !now.Before(ord.Deadline)) {
				if err = e.B.Cancel(ord); err != nil {
					return e.problem(err)
				}
				return e.problem(errors.New("Cancel requested. Confirming any partial fill."))
			}
			if ord.Close && now.After(ord.Deadline) {
				return e.problem(errors.New("Close still pending. Check Coinbase immediately."))
			}
			return e.clear()
		}
		wanted := fill.Quantity
		if ord.Close {
			wanted = p.Held - fill.Quantity
		}
		pos, err := e.B.Position(ord.Symbol)
		if err != nil {
			return e.problem(err)
		}
		if pos != signed(p.Entry.Side, wanted) {
			return e.problem(errors.New("Fill and account position differ. No further order. Check Coinbase."))
		}
		if err = e.B.ClearOrders(ord.Symbol); err != nil {
			return e.problem(err)
		}
		p.Held = wanted
		s.Receipts = append(s.Receipts, Receipt{At: now, Order: ord, Fill: fill, EntryClient: p.Entry.Client})
		s.event(now, "Order", fmt.Sprintf("%s · %s · %d filled at $%.2f · %s", ord.Symbol, ord.Side, fill.Quantity, fill.Price, fill.Status))
		if wanted == 0 {
			if ord.Close {
				return e.finish("Exit confirmed. No position or resting order.")
			}
			return e.finish("Entry ended with no fill.")
		}
		if ord.Close {
			return e.dispute("Exit incomplete. Remaining contracts need your attention on Coinbase.")
		}
		p.Phase = "Holding"
		s.Problem = ""
		if err = e.save(); err != nil {
			return err
		}
	}
	if p.Phase != "Holding" || p.Held < 1 || !validID(p.Entry.Symbol) {
		return e.dispute("Unexpected trade state. Check your account.")
	}
	actual, err := e.B.Position(p.Entry.Symbol)
	if err != nil {
		return e.problem(err)
	}
	if actual != signed(p.Entry.Side, p.Held) {
		return e.dispute("Position changed outside the strategy. Check Coinbase before recovery.")
	}
	if !s.Flatten && e.Now().Before(p.Exit) {
		return e.clear()
	}
	if err = e.B.ClearOrders(p.Entry.Symbol); err != nil {
		return e.problem(err)
	}
	p.Closing = &Order{Client: uuid(), Symbol: p.Entry.Symbol, Side: opposite(p.Entry.Side), Quantity: p.Held, Close: true, Deadline: e.Now().Add(time.Minute)}
	p.Phase = "Closing"
	return e.submit()
}
func (e *Engine) stop(close bool) error {
	s := e.S
	s.Live = false
	msg := "New entries stopped. Existing exits remain scheduled."
	if close && s.Trade != nil {
		s.Flatten = true
		msg = "Close requested. Awaiting reconciliation."
	}
	s.event(e.Now(), "Control", msg)
	return e.save()
}
func amountCents(in string) (int64, error) {
	n, err := strconv.ParseFloat(strings.TrimSpace(in), 64)
	if err != nil || !positive(n) || n > 1e9 || math.Abs(n*100-math.Round(n*100)) > 0.0001 || n < 0.01 {
		return 0, errors.New("Enter a positive USD amount with at most two decimals.")
	}
	return int64(math.Round(n * 100)), nil
}
func positive(v float64) bool { return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }
