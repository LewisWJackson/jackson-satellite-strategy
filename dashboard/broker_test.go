package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func api(t *testing.T, which string) (*realBroker, *[]string) {
	t.Helper()
	calls := []string{}
	b := &realBroker{now: instant}
	b.call = func(out any, args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		key := strings.Join(args[:min(2, len(args))], " ")
		response := ""
		switch key {
		case "api-key permissions":
			response = `{"can_view":true,"can_trade":true,"can_transfer":false,"portfolio_uuid":"example-id","portfolio_type":"DEFAULT"}`
			if which == "no trade" {
				response = strings.ReplaceAll(response, `"can_trade":true`, `"can_trade":false`)
			}
			if which == "transfer" {
				response = strings.ReplaceAll(response, `"can_transfer":false`, `"can_transfer":true`)
			}
			if which == "spot" {
				response = strings.ReplaceAll(response, "DEFAULT", "CONSUMER")
			}
		case "balance":
			response = `{"portfolio_id":"example-id","futures_balance_summary":{"available_margin":{"currency":"USD","value":"5000"}}}`
			if which == "no margin" {
				response = `{"accounts":[{"available_balance":{"value":"5000"}}]}`
			}
		case "products list":
			response = `{"products":[{"product_id":"NOL-19JAN27-CDE","product_type":"FUTURE","status":"online","price_increment":"0.01","future_product_details":{"contract_size":"10","contract_expiry_type":"EXPIRING","contract_expiry":"2027-01-19T19:30:00Z","overnight_margin_rate":{"long_margin_rate":"0.22","short_margin_rate":"0.32"}},"fcm_trading_session_details":{"is_session_open":true}}]}`
			switch which {
			case "wrong expiry":
				response = strings.ReplaceAll(response, "2027-01-19", "2027-01-20")
			case "wrong family":
				response = strings.ReplaceAll(response, "NOL-", "NGS-")
			case "wrong size":
				response = strings.ReplaceAll(response, `"10"`, `"1000"`)
			case "wrong product":
				response = strings.ReplaceAll(response, "FUTURE", "GLOBAL_PERP")
			case "closed":
				response = strings.ReplaceAll(response, "true", "false")
			case "missing overnight":
				response = strings.ReplaceAll(response, "0.22", "")
			}
		case "products best-bid-ask":
			response = `{"pricebooks":[{"product_id":"NOL-19JAN27-CDE","time":"2026-12-14T14:29:59Z","bids":[{"price":"59.98","size":"5"}],"asks":[{"price":"60.01","size":"4"}]}]}`
			if which == "stale quote" {
				response = strings.ReplaceAll(response, "14:29:59", "14:28:00")
			}
			if which == "wide spread" {
				response = strings.ReplaceAll(response, "59.98", "59.49")
			}
			if which == "no size" {
				response = strings.ReplaceAll(response, `"4"`, `"1"`)
			}
		case "orders preview":
			response = `{"commission_total":"1.50","order_margin_total":"75","predicted_liquidation_price":"45","warning":[]}`
			if which == "warning" {
				response = strings.ReplaceAll(response, "[]", `["warning"]`)
			}
			if which == "fee unknown" {
				response = strings.ReplaceAll(response, "1.50", "")
			}
			if which == "high margin" {
				response = strings.ReplaceAll(response, "75", "6000")
			}
		case "orders create":
			response = `{"order_id":"test-id","product_id":"NOL-19JAN27-CDE"}`
		case "orders get":
			response = `{"order_id":"test-id","product_id":"NOL-19JAN27-CDE","status":"FILLED","filled_size":"2","average_filled_price":"60.00","side":"BUY"}`
		case "orders close-position":
			response = `{"order_id":"test-close","success":true}`
		case "orders cancel":
			response = `{"results":[{"success":true,"order_id":"test-id"}]}`
		case "portfolios get":
			response = `{"futures_positions":[{"product_id":"NOL-19JAN27-CDE","side":"SHORT","amount":"2"}]}`
		case "orders list":
			response = `{"orders":[]}`
		default:
			t.Fatal("unexpected CLI call", key)
		}
		return json.Unmarshal([]byte(response), out)
	}
	return b, &calls
}
func TestAdapter(t *testing.T) {
	if digest(cli) != cliDigest {
		t.Fatal("CLI source changed")
	}
	b, calls := api(t, "")
	_, m, e := b.Account()
	must(t, e)
	if m != 5000 {
		t.Fatal(m)
	}
	p, e := b.Plan(180000, "BUY", schedule(instant()).Exit)
	must(t, e)
	if p.Quantity != 2 || p.LimitCents != 6001 || p.Fee != 1.50 || p.Margin < 264 || p.Exposure != 1200.20 {
		t.Fatal(p)
	}
	if strings.Contains(strings.Join(*calls, " "), "orders create") {
		t.Fatal("write in preview")
	}
	if _, err := b.Plan(5000, "BUY", schedule(instant()).Exit); err == nil {
		t.Fatal("rounded up")
	}
	o := Order{Client: "example-client-id", Symbol: symbol, Quantity: 2, Side: "BUY", LimitCents: 6001, Deadline: instant().Add(time.Minute)}
	id, e := b.Send(o)
	must(t, e)
	o.ID = id
	expected := "orders create product_id=NOL-19JAN27-CDE product_type=FUTURE side=BUY type=limit limit_price=60.01 base_size=2 time_in_force=GTD end_time=2026-12-14T14:31:00Z client_order_id=example-client-id"
	if (*calls)[len(*calls)-1] != expected {
		t.Fatal(*calls)
	}
	f, e := b.Inspect(o)
	must(t, e)
	if !f.Final || f.Quantity != 2 || f.Price != 60 {
		t.Fatal(f)
	}
	must(t, b.Cancel(o))
	must(t, b.ClearOrders(symbol))
	pos, e := b.Position(symbol)
	must(t, e)
	if pos != -2 {
		t.Fatal(pos)
	}
	o.ID = ""
	o.Close = true
	o.Client = "close-uuid"
	_, e = b.Send(o)
	must(t, e)
	if !strings.Contains((*calls)[len(*calls)-1], "orders close-position product_type=FUTURE product_id=NOL-19JAN27-CDE size=2 client_order_id=close-uuid") {
		t.Fatal("wrong exit")
	}
}
func TestReject(t *testing.T) {
	for _, tc := range []string{"no trade", "transfer", "spot", "no margin", "wrong family", "wrong size", "wrong expiry", "wrong product", "closed", "missing overnight", "stale quote", "wide spread", "no size", "warning", "fee unknown", "high margin"} {
		t.Run(tc, func(t *testing.T) {
			b, calls := api(t, tc)
			_, _, e := b.Account()
			if e == nil {
				_, e = b.Plan(180000, "BUY", schedule(instant()).Exit)
			}
			if e == nil {
				t.Fatalf("bad input accepted: %s", tc)
			}
			if strings.Contains(strings.Join(*calls, " "), "orders create") {
				t.Fatal("write on failed request")
			}
		})
	}
}
func TestRoll(t *testing.T) {
	var items []future
	for _, d := range []string{"2027-01-19", "2026-12-18", "2027-02-19"} {
		var f future
		expiry := when(d + " 14:30:00")
		f.ID = fmt.Sprintf("NOL-%s-CDE", strings.ToUpper(expiry.Format("02Jan06")))
		f.Details.Expiry = expiry
		f.Details.Size = "10"
		f.Kind = "FUTURE"
		f.Status = "online"
		f.Details.Type = "EXPIRING"
		items = append(items, f)
	}
	picked, e := choose(items, schedule(instant()).Exit)
	must(t, e)
	if picked.ID != symbol {
		t.Fatal(picked.ID)
	}
}
func TestBadKeysAndActions(t *testing.T) {
	for _, s := range []string{"", `{}`, `{"name":"wrong","privateKey":"wrong"}`} {
		if _, e := parseKey([]byte(s)); !errors.Is(e, errKey) {
			t.Fatal("accepted invalid data")
		}
	}
	f := runner("", "", credential{})
	if e := f(nil, "transfer", "amount=1"); !errors.Is(e, errResponse) {
		t.Fatal("unexpected command accepted")
	}
	for _, n := range []string{"NaN", "-12", "0", "1.001", "Inf", "1.2.3"} {
		if _, e := amountCents(n); e == nil {
			t.Fatalf("accepted %s", n)
		}
	}
}
