package main

import (
	"bytes"
	"context"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Pinned, unmodified MIT-distributed Coinbase CLI. Its source is supplied on stdin
// to the local Node runtime. No installation, update check, shell or global profile.
//
//go:embed thirdparty/coinbase-0.0.13.mjs
var cli []byte

const cliDigest = "b6c87890f99695d5699c63805ccf9f17e4d33bdfb32e698b32e0ca1952b6c6a7"

var (
	idRE        = regexp.MustCompile("^[a-zA-Z0-9_-]{4,100}$")
	contractRE  = regexp.MustCompile("^NOL-[0-9]{2}[A-Z]{3}[0-9]{2}-CDE$")
	keyRE       = regexp.MustCompile("^organizations/[A-Za-z0-9_-]+/apiKeys/[A-Za-z0-9_-]+$")
	errResponse = errors.New("Coinbase returned incomplete or unexpected data. Check the account.")
	errPerm     = errors.New("Use a default-portfolio key with View and Trade only. Leave Transfer off.")
	errKey      = errors.New("Choose the Coinbase CDP ECDSA key JSON file on this computer.")
	errFunds    = errors.New("Coinbase did not confirm available US futures margin in USD.")
	errPreview  = errors.New("Coinbase could not confirm a futures preview, fees and margin without warnings.")
	errQuote    = errors.New("No fresh two-sided NOL quote. Check market hours and try again.")
	errContract = errors.New("No eligible ten-barrel NOL contract for this trading window.")
	errOther    = errors.New("An existing NOL order or position needs attention. Check Coinbase.")
)

func safeID(id string) bool { return idRE.MatchString(id) }
func validID(s string) bool { return contractRE.MatchString(s) }

type credential struct {
	Name       string `json:"name"`
	PrivateKey string `json:"privateKey"`
}

func parseKey(raw []byte) (credential, error) {
	var c credential
	if len(raw) > 16384 || json.Unmarshal(raw, &c) != nil || !keyRE.MatchString(c.Name) {
		return credential{}, errKey
	}
	c.PrivateKey = strings.ReplaceAll(c.PrivateKey, `\n`, "\n")
	block, rest := pem.Decode([]byte(c.PrivateKey))
	if block == nil || block.Type != "EC PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return credential{}, errKey
	}
	k, e := x509.ParseECPrivateKey(block.Bytes)
	if e != nil || k.Curve.Params().Name != "P-256" {
		return credential{}, errKey
	}
	return c, nil
}
func runtimePath() string {
	paths := []string{"/opt/homebrew/bin/node", "/usr/local/bin/node", "/usr/bin/node"}
	if runtime.GOOS == "windows" {
		paths = []string{filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe")}
	}
	for _, p := range paths {
		if f, e := os.Stat(p); e == nil && f.Mode().IsRegular() {
			return p
		}
	}
	return ""
}
func checkRuntime(path string) bool {
	if path == "" || digest(cli) != cliDigest {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, "--version")
	c.Env = systemEnv()
	hide(c)
	v, e := c.Output()
	if e != nil {
		return false
	}
	n, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(string(v), "v"), ".")[0])
	return n >= 22
}
func systemEnv() []string {
	env := []string{"CI=1"}
	for _, k := range []string{"HOME", "USERPROFILE", "SystemRoot", "WINDIR", "TEMP", "TMP", "LOCALAPPDATA"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type callFunc func(out any, args ...string) error

func runner(node, dir string, c credential) callFunc {
	return func(out any, args ...string) error {
		// Only the specific operations used below can reach the broker.
		if len(args) == 0 {
			return errResponse
		}
		pair := strings.Join(args[:min(2, len(args))], " ")
		switch pair {
		case "api-key permissions", "balance", "products list", "products best-bid-ask", "portfolios get", "orders list", "orders get", "orders preview", "orders create", "orders close-position", "orders cancel":
		default:
			return errResponse
		}
		if node == "" || c.Name == "" || c.PrivateKey == "" || digest(cli) != cliDigest {
			return errKey
		}
		ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		cmd := exec.CommandContext(ctx, node, append([]string{"--input-type=module", "-", "--env", "live"}, args...)...)
		cmd.Env = append(systemEnv(), "COINBASE_NO_HISTORY=1", "COINBASE_NO_UPDATE_CHECK=1", "COINBASE_TRANSPORT=agent", "COINBASE_CONFIG_DIR="+filepath.Join(dir, "cli"), "COINBASE_KEY_ID="+c.Name, "COINBASE_KEY_SECRET="+c.PrivateKey)
		cmd.Stdin = bytes.NewReader(cli)
		cmd.Dir = dir
		hide(cmd)
		// Never return raw process messages or account responses to the UI.
		buf, e := cmd.Output()
		if e != nil {
			return fmt.Errorf("Coinbase %s did not complete. Check connectivity, permissions and account access.", pair)
		}
		if len(buf) > 8<<20 || json.Unmarshal(buf, out) != nil {
			return errResponse
		}
		return nil
	}
}

type realBroker struct {
	call      callFunc
	now       func() time.Time
	portfolio string
	available float64
}
type value string

func (v *value) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte("null")) {
		*v = ""
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		*v = value(s)
		return nil
	}
	var obj struct {
		Value value `json:"value"`
	}
	if raw[0] == '{' {
		if json.Unmarshal(raw, &obj) != nil {
			return errResponse
		}
		*v = obj.Value
		return nil
	}
	*v = value(raw)
	return nil
}
func (v value) num() float64 {
	n, e := strconv.ParseFloat(string(v), 64)
	if e != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return math.NaN()
	}
	return n
}
func (v value) whole() (int, error) {
	n := v.num()
	if !(n >= 0 && n <= 1000000) || math.Trunc(n) != n {
		return 0, errResponse
	}
	return int(n), nil
}
func (b *realBroker) Identity() (string, error) {
	var p struct {
		View     bool   `json:"can_view"`
		Trade    bool   `json:"can_trade"`
		Transfer *bool  `json:"can_transfer"`
		ID       string `json:"portfolio_uuid"`
		Type     string `json:"portfolio_type"`
	}
	if e := b.call(&p, "api-key", "permissions"); e != nil {
		return "", e
	}
	if !p.View || !p.Trade || p.Transfer == nil || *p.Transfer || !safeID(p.ID) || p.Type != "DEFAULT" {
		return "", errPerm
	}
	if b.portfolio != "" && b.portfolio != p.ID {
		return "", errPerm
	}
	b.portfolio = p.ID
	return digest([]byte(p.ID)), nil
}
func (b *realBroker) Account() (string, float64, error) {
	id, e := b.Identity()
	if e != nil {
		return "", 0, e
	}
	var a struct {
		ID string `json:"portfolio_id"`
		F  struct {
			Margin struct {
				Value    value
				Currency string
			} `json:"available_margin"`
		} `json:"futures_balance_summary"`
	}
	if e := b.call(&a, "balance"); e != nil {
		return "", 0, e
	}
	m := a.F.Margin.Value.num()
	if a.ID != "" && a.ID != b.portfolio || a.F.Margin.Currency != "USD" || math.IsNaN(m) {
		return "", 0, errFunds
	}
	b.available = m
	return id, m, nil
}

type future struct {
	ID       string `json:"product_id"`
	Kind     string `json:"product_type"`
	Status   string
	Disabled bool  `json:"trading_disabled"`
	Tick     value `json:"price_increment"`
	Details  struct {
		Size      value     `json:"contract_size"`
		Expiry    time.Time `json:"contract_expiry"`
		Type      string    `json:"contract_expiry_type"`
		Overnight struct {
			Long  value `json:"long_margin_rate"`
			Short value `json:"short_margin_rate"`
		} `json:"overnight_margin_rate"`
	} `json:"future_product_details"`
	Session struct {
		Open *bool `json:"is_session_open"`
	} `json:"fcm_trading_session_details"`
}

func choose(products []future, exit time.Time) (future, error) {
	sort.Slice(products, func(i, j int) bool { return products[i].Details.Expiry.Before(products[j].Details.Expiry) })
	for _, f := range products {
		if !validID(f.ID) || f.Kind != "FUTURE" || f.Disabled || f.Details.Size.num() != 10 || f.Details.Type != "EXPIRING" || f.Details.Expiry.Before(exit.Add(minExpiry)) {
			continue
		}
		if !strings.EqualFold(f.Details.Expiry.UTC().Format("02Jan06"), f.ID[4:11]) {
			continue
		}
		if !strings.EqualFold(f.Status, "online") && !strings.EqualFold(f.Status, "active") && f.Status != "TRADING" {
			continue
		}
		return f, nil
	}
	return future{}, errContract
}
func (b *realBroker) contract(exit time.Time) (future, error) {
	var all []future
	cur := ""
	for i := 0; i < 8; i++ {
		var list struct {
			Items  []future `json:"products"`
			More   bool     `json:"has_next"`
			Cursor string
		}
		args := []string{"products", "list", "product_type=FUTURE", "limit=250"}
		if cur != "" {
			args = append(args, "cursor="+cur)
		}
		if e := b.call(&list, args...); e != nil {
			return future{}, e
		}
		all = append(all, list.Items...)
		if !list.More {
			return choose(all, exit)
		}
		if cur == list.Cursor || list.Cursor == "" {
			break
		}
		cur = list.Cursor
	}
	return future{}, errContract
}

type priceLevel struct{ Price, Size value }
type book struct {
	ID         string `json:"product_id"`
	Bids, Asks []priceLevel
	Time       time.Time
}

func (b *realBroker) book(id string) (book, error) {
	var q struct {
		Books []book `json:"pricebooks"`
	}
	if e := b.call(&q, "products", "best-bid-ask", "product_ids="+id, "product_type=FUTURE"); e != nil {
		return book{}, e
	}
	for _, o := range q.Books {
		if o.ID == id && len(o.Bids) > 0 && len(o.Asks) > 0 {
			return o, nil
		}
	}
	return book{}, errQuote
}
func entryArgs(o Order) []string {
	return []string{"product_id=" + o.Symbol, "product_type=FUTURE", "side=" + o.Side, "type=limit", "limit_price=" + fmt.Sprintf("%.2f", float64(o.LimitCents)/100), "base_size=" + strconv.Itoa(o.Quantity), "time_in_force=GTD", "end_time=" + o.Deadline.UTC().Format(time.RFC3339)}
}
func (b *realBroker) Plan(cap int64, side string, exit time.Time) (Plan, error) {
	var p Plan
	if !positive(b.available) {
		return p, errFunds
	}
	f, err := b.contract(exit)
	if err != nil {
		return p, err
	}
	if f.Session.Open != nil && !*f.Session.Open {
		return p, errors.New("The futures session is closed. Retry during market hours.")
	}
	q, err := b.book(f.ID)
	if err != nil {
		return p, err
	}
	bid, ask := q.Bids[0].Price.num(), q.Asks[0].Price.num()
	now := b.now()
	if !positive(bid) || !positive(ask) || ask < bid || ask-bid > 0.10+1e-9 || q.Time.After(now.Add(2*time.Second)) || now.Sub(q.Time) > 20*time.Second {
		return p, errQuote
	}
	if f.Tick != "" && f.Tick.num() != 0.01 {
		return p, errContract
	}
	if side != "BUY" && side != "SELL" {
		return p, errPreview
	}
	price, rate, size := ask, f.Details.Overnight.Long.num(), q.Asks[0].Size.num()
	if side == "SELL" {
		price, rate, size = bid, f.Details.Overnight.Short.num(), q.Bids[0].Size.num()
	}
	if !positive(rate) || rate > 1 {
		return p, errors.New("No verified overnight margin rate for this contract.")
	}
	unit := int64(math.Ceil(ask*100-1e-7)) * 10
	if unit <= 0 || unit > 1e10 {
		return p, errQuote
	}
	qty := int(cap / unit)
	if qty == 0 {
		return p, fmt.Errorf("One whole contract currently represents $%.2f. Increase the limit or leave trading off.", float64(unit)/100)
	}
	if qty > 100000 || !positive(size) || float64(qty) > size {
		return p, errors.New("Top-of-book liquidity is below the requested size. Reduce exposure.")
	}
	p = Plan{Contract: f.ID, Expiry: f.Details.Expiry, At: q.Time, Side: side, Price: price, LimitCents: int64(math.Round(price * 100)), Quantity: qty, Exposure: float64(unit*int64(qty)) / 100, Available: b.available}
	if math.Abs(float64(p.LimitCents)/100-price) > 1e-7 {
		return Plan{}, errQuote
	}
	deadline := now.Add(entryWindow)
	sig := schedule(now)
	if !now.Before(sig.Entry) && now.Before(sig.Entry.Add(entryWindow)) {
		deadline = sig.Entry.Add(entryWindow)
	}
	var view struct {
		Fee         value `json:"commission_total"`
		Margin      value `json:"order_margin_total"`
		Liquidation value `json:"predicted_liquidation_price"`
		Warning     json.RawMessage
		Errs        []string
	}
	o := Order{Symbol: p.Contract, Side: side, Quantity: qty, LimitCents: p.LimitCents, Deadline: deadline}
	if err = b.call(&view, append([]string{"orders", "preview"}, entryArgs(o)...)...); err != nil {
		return Plan{}, err
	}
	switch string(view.Warning) {
	case "", "null", "[]", `""`, "false", `"UNKNOWN"`, `["UNKNOWN"]`:
	default:
		return Plan{}, errPreview
	}
	if len(view.Errs) > 0 || !(view.Fee.num() >= 0) || !positive(view.Margin.num()) {
		return Plan{}, errPreview
	}
	p.Fee = view.Fee.num()
	p.Margin = math.Ceil(math.Max(p.Exposure*rate, view.Margin.num())*100) / 100
	if v := view.Liquidation.num(); positive(v) {
		p.Liquidation = v
	}
	return p, validatePlan(p, cap, side, exit, b.now())
}
func (b *realBroker) Position(symbol string) (int, error) {
	if !validID(symbol) || !safeID(b.portfolio) {
		return 0, errResponse
	}
	var data struct {
		Futures *[]struct {
			ID     string `json:"product_id"`
			Side   string
			Amount value
		} `json:"futures_positions"`
	}
	if e := b.call(&data, "portfolios", "get", b.portfolio); e != nil {
		return 0, e
	}
	if data.Futures == nil {
		return 0, errResponse
	}
	pos := 0
	for _, r := range *data.Futures {
		if !strings.HasPrefix(r.ID, "NOL-") {
			continue
		}
		v, err := r.Amount.whole()
		if err != nil {
			return 0, err
		}
		if v == 0 {
			continue
		}
		if r.ID != symbol || pos != 0 {
			return 0, errOther
		}
		switch strings.TrimPrefix(r.Side, "FUTURES_POSITION_SIDE_") {
		case "LONG":
			pos = v
		case "SHORT":
			pos = -v
		default:
			return 0, errResponse
		}
	}
	return pos, nil
}
func (b *realBroker) ClearOrders(symbol string) error {
	if !validID(symbol) {
		return errContract
	}
	var data struct {
		Orders *[]struct {
			ID string `json:"product_id"`
		} `json:"orders"`
		More bool `json:"has_next"`
	}
	if e := b.call(&data, "orders", "list", "product_type=FUTURE", "status=OPEN"); e != nil {
		return e
	}
	if data.More || data.Orders == nil {
		return errResponse
	}
	for _, o := range *data.Orders {
		if o.ID == "" || strings.HasPrefix(o.ID, "NOL-") {
			return errOther
		}
	}
	return nil
}
func (b *realBroker) Send(o Order) (string, error) {
	if !validID(o.Symbol) || !safeID(o.Client) || o.Quantity < 1 || (o.Side != "BUY" && o.Side != "SELL") || o.ID != "" {
		return "", errResponse
	}
	var r struct {
		ID      string `json:"order_id"`
		Product string `json:"product_id"`
		Client  string `json:"client_order_id"`
		Success *bool
	}
	var args []string
	if o.Close {
		args = []string{"orders", "close-position", "product_type=FUTURE", "product_id=" + o.Symbol, "size=" + strconv.Itoa(o.Quantity)}
	} else {
		if o.LimitCents < 1 || !b.now().Before(o.Deadline) {
			return "", errQuote
		}
		args = append([]string{"orders", "create"}, entryArgs(o)...)
	}
	args = append(args, "client_order_id="+o.Client)
	if e := b.call(&r, args...); e != nil {
		return "", e
	}
	if !safeID(r.ID) || r.Success != nil && !*r.Success || r.Client != "" && r.Client != o.Client || r.Product != "" && r.Product != o.Symbol {
		return "", errResponse
	}
	return r.ID, nil
}
func (b *realBroker) Inspect(o Order) (Fill, error) {
	var r struct {
		ID           string `json:"order_id"`
		Product      string `json:"product_id"`
		Side, Status string
		Size         value `json:"filled_size"`
		Price        value `json:"average_filled_price"`
		Fees         value `json:"total_fees"`
	}
	if !safeID(o.ID) {
		return Fill{}, errResponse
	}
	if e := b.call(&r, "orders", "get", o.ID, "product_type=FUTURE"); e != nil {
		return Fill{}, e
	}
	if r.ID != o.ID || r.Product != o.Symbol || r.Side != o.Side {
		return Fill{}, errResponse
	}
	qty, err := r.Size.whole()
	if err != nil {
		return Fill{}, err
	}
	f := Fill{Status: r.Status, Quantity: qty}
	if v := r.Fees.num(); v >= 0 {
		f.Fee = &v
	}
	if qty > 0 {
		f.Price = r.Price.num()
		if !positive(f.Price) {
			return Fill{}, errResponse
		}
	}
	switch r.Status {
	case "FILLED":
		if qty != o.Quantity {
			return Fill{}, errResponse
		}
		f.Final = true
	case "CANCELLED", "CANCELED", "EXPIRED", "FAILED", "REJECTED":
		f.Final = true
	case "PENDING", "OPEN", "QUEUED", "CANCEL_QUEUED", "PARTIALLY_FILLED", "PENDING_CANCEL":
	default:
		return Fill{}, errResponse
	}
	return f, nil
}
func (b *realBroker) Cancel(o Order) error {
	if o.Close || !safeID(o.ID) {
		return errResponse
	}
	var r struct {
		Results []struct {
			Success bool
			ID      string `json:"order_id"`
		}
	}
	if err := b.call(&r, "orders", "cancel", "product_type=FUTURE", `order_ids:=["`+o.ID+`"]`); err != nil {
		return err
	}
	if len(r.Results) != 1 || !r.Results[0].Success || r.Results[0].ID != o.ID {
		return errResponse
	}
	return nil
}
