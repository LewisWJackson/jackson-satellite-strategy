// Jackson Satelite Strategy. Single-user service with a loopback-only dashboard.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"jackson.local/satellite/internal/launch"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

//go:embed strategy.json
var description []byte
var errVault = errors.New("Could not access secure storage. Unlock the system keychain. Linux requires Secret Service and secret-tool.")
var errBusy = errors.New("Wait for the current operation to finish.")

const address = "127.0.0.1:47261"

type Snapshot struct {
	Link                                           Link
	Completed                                      []HistoryItem
	Open                                           *OpenView
	MarginAt                                       time.Time
	App, Version, Strategy                         string
	Offline, Node, Connected, Live, Flatten, Fault bool
	Now, LastSync, LastAttempt, Next               time.Time
	Signal                                         Signal
	Trade                                          *Trade
	FeedError, Problem, AccountLabel               string
	CapCents                                       int64
	Margin                                         float64
	Preview                                        []Plan
	History                                        []Observation
	Events                                         []Event
}
type App struct {
	marking  atomic.Bool
	lastMark markQuote
	lastRead time.Time
	mu       sync.Mutex
	Engine
	dir, token, addr, node string
	offline                bool
	stopFlag, syncing      atomic.Bool
	lastRestore            time.Time
	snap                   atomic.Value
	margin                 float64
	marginAt               time.Time
	preview                []Plan
	lastPoll               time.Time
	clock                  func() time.Time
}
type action struct {
	Op, Amount, Key string
	Consent         bool
}

func (a *App) publish() {
	s := a.S
	now := a.clock()
	d := s.Signal
	next := nextWeek(now).Cutoff
	if s.Trade != nil {
		next = s.Trade.Exit
	} else if d.Side != "" && d.Entry.After(now) && d.Week == schedule(now).Week {
		next = d.Entry
	}
	v := Snapshot{App: "Jackson Satelite Strategy", Version: version, Strategy: strategyID, Offline: a.offline, Node: a.node != "", Connected: a.B != nil, Live: s.Live, Flatten: s.Flatten, Fault: a.Fault, Now: now, LastSync: s.LastSync, LastAttempt: s.LastAttempt, Next: next, Signal: d, Trade: s.Trade, Problem: s.Problem, FeedError: s.FeedError, Margin: a.margin, Preview: a.preview, History: asOf(s.Radar, now), Events: s.Events, CapCents: s.CapCents}
	if len(s.AccountHash) >= 8 {
		v.AccountLabel = "Default · " + s.AccountHash[:8]
	}
	v.Link = a.linkState()
	a.lastRead = v.Link.LastRead
	v.MarginAt = a.marginAt
	v.Completed, v.Open = performance(s)
	a.mark(v.Open)
	if err := a.writeShared(v); err != nil {
		v.Problem = shareErr.Error() + " " + v.Problem
	}
	data, _ := json.Marshal(v)
	a.snap.Store(data)
	// A stale status file is a snapshot, never evidence that the process is still alive.
	public := map[string]any{"strategy": strategyID, "version": version, "checked_at": now, "live": s.Live, "connected": a.B != nil, "has_trade": s.Trade != nil, "feed_sync": s.LastSync, "feed_issue": s.FeedError, "next_event": next, "issue": s.Problem, "offline": a.offline,
		"broker_runtime": a.node != "", "local_key_linked": s.AccountHash != "", "feed_observations": len(v.History), "decision_week": d.Week, "decision": d.Side, "decision_reason": d.Reason, "exposure_limit_usd": float64(s.CapCents) / 100, "previewed": len(a.preview) > 0 && !now.Before(a.preview[0].At) && now.Sub(a.preview[0].At) <= 5*time.Minute, "fault": a.Fault}
	if s.Trade != nil {
		public["order_phase"] = s.Trade.Phase
		public["product"] = s.Trade.Entry.Symbol
		public["confirmed_contracts"] = signed(s.Trade.Entry.Side, s.Trade.Held)
		public["target_exit"] = s.Trade.Exit
	}
	b, _ := json.MarshalIndent(public, "", "  ")
	_ = atomicWrite(filepath.Join(a.dir, "status.json"), b)
}
func (a *App) attach(raw []byte, fresh bool) error {
	if a.offline || a.node == "" {
		return errors.New("This computer needs Node.js 22 or newer for the local Coinbase CLI.")
	}
	key, err := parseKey(raw)
	if err != nil {
		return err
	}
	run := runner(a.node, a.dir, key)
	broker := &realBroker{now: a.clock, call: func(v any, args ...string) error {
		if len(args) > 1 && args[0] == "orders" && args[1] == "create" && a.stopFlag.Load() {
			return errors.New("Entries stopped.")
		}
		return run(v, args...)
	}}
	var id string
	var margin float64
	if a.S.Trade != nil {
		id, err = broker.Identity()
	} else {
		id, margin, err = broker.Account()
	}
	if err != nil {
		return err
	}
	if a.S.AccountHash != "" && id != a.S.AccountHash {
		return errors.New("Different account. Disconnect the previous account before changing portfolios.")
	}
	if fresh {
		clean, _ := json.Marshal(key)
		defer clear(clean)
		if err = vaultWrite(a.dir, clean); err != nil {
			return err
		}
		a.S.event(a.clock(), "Account", "Default portfolio and US futures balance confirmed.")
	}
	a.margin = margin
	a.marginAt = time.Time{}
	if a.S.Trade == nil {
		a.marginAt = a.clock()
	}
	a.B = broker
	a.S.AccountHash = id
	a.preview = nil
	if a.S.Trade == nil {
		a.S.Problem = ""
	}
	return a.save()
}
func (a *App) restore() error {
	if a.S.AccountHash == "" || a.offline {
		return nil
	}
	b, err := vaultRead(a.dir)
	if err != nil {
		return err
	}
	defer clear(b)
	return a.attach(b, false)
}
func (a *App) review(amount string) error {
	if a.B == nil {
		return errors.New("Connect Coinbase to check the contract and fees.")
	}
	a.preview = nil
	n, err := amountCents(amount)
	if err != nil {
		return err
	}
	if err = a.match(); err != nil {
		return err
	}
	target := a.S.Signal
	if target.Side == "" || !target.Entry.After(a.clock()) {
		target = nextWeek(a.clock())
	}
	sides := []string{"BUY", "SELL"}
	if target.Side != "" {
		sides = []string{target.Side}
	}
	plans := []Plan{}
	for _, side := range sides {
		p, er := a.B.Plan(n, side, target.Exit)
		if er != nil {
			return er
		}
		if er = validatePlan(p, n, side, target.Exit, a.clock()); er != nil {
			return er
		}
		if len(plans) > 0 && plans[0].Contract != p.Contract {
			return errContract
		}
		plans = append(plans, p)
	}
	if pos, er := a.B.Position(plans[0].Contract); er != nil {
		return er
	} else if pos != 0 {
		return errOther
	}
	if er := a.B.ClearOrders(plans[0].Contract); er != nil {
		return er
	}
	a.S.CapCents = n
	a.preview = plans
	a.margin = plans[0].Available
	a.marginAt = a.clock()
	a.S.Problem = ""
	a.S.event(a.clock(), "Review", "Saved maximum exposure and checked contract fees. No order sent.")
	return a.save()
}
func (a *App) act(x action) error {
	if a.offline {
		return errors.New("Offline inspection. Account and network actions are unavailable.")
	}
	if x.Op == "sync" {
		return a.syncRadar()
	}
	stopping := x.Op == "stop" || x.Op == "close"
	if stopping {
		a.stopFlag.Store(true)
		if err := atomicWrite(filepath.Join(a.dir, "pause"), []byte("stop")); err != nil {
			return errors.New("Could not persist a pause. Check the service.")
		}
		a.mu.Lock()
	} else if !a.mu.TryLock() {
		return errBusy
	}
	defer a.mu.Unlock()
	defer a.publish()
	s := a.S
	if a.Fault {
		return errors.New(s.Problem)
	}
	if stopping {
		if err := a.stop(x.Op == "close"); err != nil {
			return err
		}
		a.lastPoll = time.Time{}
		return nil
	}
	if x.Op == "unshare" {
		return a.unlink()
	}
	if (x.Op == "claude" || x.Op == "other") && x.Consent {
		if err := a.setupLink(); err != nil {
			return err
		}
		if x.Op == "claude" {
			go launchExtension(filepath.Join(a.dir, "assistant", extensionFile))
		}
		return nil
	}
	if x.Op == "restore" && a.B == nil && s.AccountHash != "" {
		return a.restore()
	}
	if x.Op == "reconcile" && !s.Live && s.Trade != nil && s.Trade.Phase == "Check Coinbase" && x.Consent {
		p := s.Trade
		deadline := p.Entry.Deadline
		if p.Closing != nil {
			deadline = p.Closing.Deadline
		}
		if a.clock().Before(deadline.Add(time.Minute)) {
			return errors.New("Allow time for order updates before checking again.")
		}
		if e := a.match(); e != nil {
			return e
		}
		if pos, er := a.B.Position(p.Entry.Symbol); er != nil {
			return er
		} else if pos != 0 {
			return errOther
		}
		if e := a.B.ClearOrders(p.Entry.Symbol); e != nil {
			return e
		}
		a.preview = nil
		return a.finish("Manual review completed. Position and open orders checked. Trading remains off.")
	}
	if s.Live || s.Trade != nil {
		return errors.New("Stop entries and resolve the current position before changing setup.")
	}
	switch x.Op {
	case "import":
		if !x.Consent {
			return errors.New("Confirm that this is your own default portfolio.")
		}
		return a.attach([]byte(x.Key), true)
	case "forget":
		if s.AccountHash == "" {
			return nil
		}
		if err := vaultDelete(a.dir); err != nil {
			return err
		}
		a.B = nil
		a.preview = nil
		s.CapCents = 0
		s.AccountHash = ""
		a.margin = 0
		a.marginAt = time.Time{}
		s.Problem = ""
		s.event(a.clock(), "Account", "Local key removed. The key still exists on Coinbase.")
		return a.save()
	case "review":
		return a.review(x.Amount)
	case "start":
		n, er := amountCents(x.Amount)
		if !x.Consent || er != nil || s.CapCents != n || a.B == nil || len(a.preview) == 0 || a.clock().Before(a.preview[0].At) || a.clock().Sub(a.preview[0].At) > 5*time.Minute {
			return errors.New("Review the amount and confirm the live schedule first.")
		}
		if s.LastSync.IsZero() || s.LastSync.After(a.clock()) || s.FeedError != "" || a.clock().Sub(s.LastSync) > maxSyncAge {
			return errors.New("Refresh the radar feed first.")
		}
		if e := a.match(); e != nil {
			return e
		}
		if err := os.Remove(filepath.Join(a.dir, "pause")); err != nil && !os.IsNotExist(err) {
			return err
		}
		a.stopFlag.Store(false)
		s.EnabledAt = a.clock()
		s.Live = true
		s.Problem = ""
		s.event(s.EnabledAt, "Control", "Live schedule enabled by the viewer. No catch-up trade.")
		a.preview = nil
		return a.save()
	}
	return errors.New("Unknown action.")
}
func (a *App) syncRadar() error {
	if a.offline {
		return errors.New("Offline")
	}
	if !a.syncing.CompareAndSwap(false, true) {
		return errBusy
	}
	defer a.syncing.Store(false)
	b, er := downloadRadar()
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.publish()
	er = a.S.ingest(a.clock(), b, er)
	if err := a.save(); err != nil {
		return err
	}
	return er
}
func (a *App) step() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock()
	s := a.S
	if !a.offline && !a.syncing.Load() && (now.Sub(s.LastAttempt) >= 30*time.Minute || s.FeedError != "" && now.Sub(s.LastAttempt) >= 5*time.Minute) {
		go a.syncRadar()
	}
	if a.offline {
		return
	}
	if s.Sharing && !a.lastRead.Equal(a.linkState().LastRead) {
		a.publish()
	}
	if s.AccountHash != "" && a.B == nil && now.Sub(a.lastRestore) > 5*time.Minute {
		a.lastRestore = now
		if e := a.restore(); e != nil {
			_ = a.problem(e)
		}
	}
	wait := time.Minute
	if s.Trade != nil && (s.Trade.Phase != "Holding" || s.Flatten || !now.Before(s.Trade.Exit)) {
		wait = 5 * time.Second
	}
	entry := schedule(now).Entry
	if now.Sub(a.lastPoll) < wait && s.Signal.Week == schedule(now).Week && !(s.Live && !now.Before(entry) && a.lastPoll.Before(entry)) && !(s.Trade != nil && a.lastPoll.Before(s.Trade.Exit) && !now.Before(s.Trade.Exit)) {
		return
	}
	a.lastPoll = now
	if a.stopFlag.Load() {
		s.Live = false
	}
	_ = a.tick()
	a.requestMark()
	a.publish()
}
func (a *App) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; font-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'none'")
	if r.Host != a.addr || r.URL.RawQuery != "" {
		w.WriteHeader(403)
		return
	}
	path := r.URL.Path
	if path == "/api/instance" && r.Method == "GET" && len(a.token) == 43 {
		n := r.Header.Get("X-Instance-Challenge")
		if len(n) != 43 {
			w.WriteHeader(403)
			return
		}
		_, _ = w.Write(instanceProof(a.token, n))
		return
	}
	if path == "/" || path == "/ui.css" || path == "/ui.js" || path == "/site.svg" || path == "/mark.svg" {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		if path == "/" {
			path = "/index.html"
		}
		data, err := assets.ReadFile("web" + path)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml"}[filepath.Ext(path)])
		w.Write(data)
		return
	}
	if len(a.token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.token)) != 1 {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "GET" && path == "/api/state" {
		w.Write(a.snap.Load().([]byte))
		return
	}
	if r.Method != "POST" || path != "/api/action" || r.Header.Get("Origin") != "http://"+a.addr || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(403)
		return
	}
	var input action
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 24576))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(&struct{}{}) != io.EOF {
		w.WriteHeader(400)
		return
	}
	if e := a.act(input); e != nil {
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": e.Error()})
		return
	}
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// A second launch must never pass the local session to an unrelated listener.
func instanceProof(token, challenge string) []byte {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte("JacksonSatellite/instance/" + challenge))
	return mac.Sum(nil)
}
func existing(addr, session string, open func(string) error) bool {
	buf, er := os.ReadFile(session)
	if er != nil || len(buf) != 43 {
		return false
	}
	if _, er = base64.RawURLEncoding.DecodeString(string(buf)); er != nil {
		return false
	}
	challenge := base64.RawURLEncoding.EncodeToString(makeToken())
	request, er := http.NewRequest("GET", "http://"+addr+"/api/instance", nil)
	if er != nil {
		return false
	}
	request.Header.Set("X-Instance-Challenge", challenge)
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, er := client.Do(request)
	if er != nil {
		return false
	}
	defer response.Body.Close()
	mac, er := io.ReadAll(io.LimitReader(response.Body, 33))
	if er != nil || response.StatusCode != 200 || !hmac.Equal(mac, instanceProof(string(buf), challenge)) {
		return false
	}
	if open != nil {
		return open("http://"+addr+"/#"+string(buf)) == nil
	}
	return true
}
func openUI(url string) {
	_ = launch.OpenLocal(url)
}
func dirForUser() (string, error) {
	p, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(p, "JacksonSatellite"), nil
}
func run() error {
	dashboard := flag.Bool("open-dashboard", false, "open the verified running dashboard only")
	setup := flag.Bool("open-setup", false, "open the local dashboard and Coinbase key settings in Chrome for a new connection")
	progress := flag.Bool("setup-status", false, "show only the next setup action for a verified running service")
	info := flag.Bool("strategy", false, "print the embedded strategy specification")
	buildVersion := flag.Bool("version", false, "print the build version")
	headless := flag.Bool("no-browser", false, "run the local service without opening the page")
	offline := flag.Bool("offline", false, "inspect in an isolated directory with all account and external network functions disabled")
	check := flag.Bool("status", false, "print the redacted local status snapshot and its timestamp")
	work := flag.String("data-dir", "", "isolated inspection directory (offline only)")
	flag.Parse()
	if *info {
		fmt.Print(string(description))
		return nil
	}
	if *buildVersion {
		fmt.Println(version)
		return nil
	}
	dir, e := dirForUser()
	if e != nil {
		return e
	}
	if *work != "" && !*offline {
		return errors.New("custom directory requires offline inspection")
	}
	addr := address
	if *setup || *progress {
		if (*setup && *progress) || *offline || *dashboard || *headless || *check || flag.NArg() != 0 {
			return errors.New("run one setup command at a time against the installed service")
		}
		return guidedSetup(dir, addr, *setup, launch.OpenSetupPage, launch.OpenKeySettings)
	}
	if *offline {
		addr = "127.0.0.1:0"
		if *work == "" {
			return errors.New("supply an isolated --data-dir for offline inspection")
		}
		dir, e = filepath.Abs(*work)
		if e != nil {
			return e
		}
		real, _ := dirForUser()
		if dir == real {
			return errors.New("use an isolated inspection folder")
		}
	}
	if *dashboard {
		if *offline || *headless {
			return errors.New("dashboard launcher requires an interactive session")
		}
		for i := 0; i < 40; i++ {
			if existing(addr, filepath.Join(dir, "session"), launch.OpenLocal) {
				return nil
			}
			time.Sleep(300 * time.Millisecond)
		}
		return errors.New("The installed service could not be verified. Check startup and any open position.")
	}
	if *check {
		b, err := os.ReadFile(filepath.Join(dir, "status.json"))
		if err != nil {
			return errors.New("No status snapshot available.")
		}
		fmt.Println(string(b))
		return nil
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if info, er := os.Lstat(dir); er != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("unsafe data folder")
	}
	if runtime.GOOS != "windows" {
		if e = os.Chmod(dir, 0700); e != nil {
			return e
		}
	}
	session := filepath.Join(dir, "session")
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		open := launch.OpenLocal
		if *headless {
			open = nil
		}
		if !*offline && existing(addr, session, open) {
			return nil
		}
		return errors.New("Local service port in use.")
	}
	defer listener.Close()
	s, e := loadState(dir)
	if e != nil {
		return e
	}
	if _, er := os.Stat(filepath.Join(dir, "pause")); er == nil || !os.IsNotExist(er) {
		s.Live = false
	}
	a := &App{dir: dir, offline: *offline, addr: listener.Addr().String(), clock: time.Now}
	a.Engine = Engine{S: s, Now: a.clock, Save: func() error { return persist(dir, s) }}
	if *offline {
		s.Live = false
	} else if node := runtimePath(); checkRuntime(node) {
		a.node = node
	}
	a.token = base64.RawURLEncoding.EncodeToString(makeToken())
	if e = atomicWrite(session, []byte(a.token)); e != nil {
		return e
	}
	defer os.Remove(session)
	s.decideWeek(a.clock())
	a.publish()
	srv := &http.Server{Handler: http.HandlerFunc(a.serve), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 150 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	if *offline {
		fmt.Println(a.addr)
	}
	if !*headless {
		go openUI("http://" + a.addr + "/#" + a.token)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticks := time.NewTicker(2 * time.Second)
	defer ticks.Stop()
	a.step()
	for {
		select {
		case <-ctx.Done():
			x, c := context.WithTimeout(context.Background(), 5*time.Second)
			defer c()
			return srv.Shutdown(x)
		case err := <-done:
			return err
		case <-ticks.C:
			a.step()
		}
	}
}
func makeToken() []byte { v := make([]byte, 32); _, _ = rand.Read(v); return v }
func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
