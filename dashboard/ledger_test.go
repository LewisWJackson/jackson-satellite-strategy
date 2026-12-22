package main

import (
	"encoding/csv"
	"os"
	"testing"
	"time"
)

// Only the publisher runs this optional comparison. The historical available_at field
// is a proxy for receipt. It cannot establish what a subscriber knew in real time.
func TestPublishedDirections(t *testing.T) {
	path := os.Getenv("JACKSON_LEDGER_TEST")
	if path == "" || os.Getenv("JACKSON_FEED_TEST") == "" {
		t.Skip("private reference CSVs not supplied")
	}
	data, err := os.ReadFile(os.Getenv("JACKSON_FEED_TEST"))
	if err != nil {
		t.Fatal(err)
	}
	obs, err := parseFeed(data, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for i := range obs {
		obs[i].Received = obs[i].Available
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{}
	for _, r := range rows[1:] {
		if r[7] != "USO_early" || r[8] != "0" || r[9] != "radar" {
			continue
		}
		expected[r[0]] = map[string]string{"1": "BUY", "-1": "SELL"}[r[10]]
	}
	var buys, sells, extras int
	for date := when("2024-01-01 00:00:00"); !date.After(when("2026-12-14 00:00:00")); date = date.AddDate(0, 0, 7) {
		s := decide(obs, date)
		if want, ok := expected[s.Week]; ok {
			if s.Side != want || want == "" {
				t.Errorf("%s got %q (%s) want %s", s.Week, s.Side, s.Reason, want)
				continue
			}
			if s.Side == "BUY" {
				buys++
			} else {
				sells++
			}
		} else if s.Side != "" {
			extras++
			t.Logf("additional candidate outside matched ledger %s %s", s.Week, s.Side)
		}
	}
	t.Logf("Historical direction parity %d/%d (%d long, %d short), additional candidate dates %d", buys+sells, len(expected), buys, sells, extras)
	if len(expected) != 70 || buys != 33 || sells != 37 {
		t.Fail()
	}
}
