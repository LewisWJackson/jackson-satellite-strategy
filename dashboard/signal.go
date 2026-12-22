package main

import (
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	version     = "0.1.0"
	strategyID  = "jackson-cushing-radar"
	feedURL     = "https://research-api.pelyr.com/v1/oil-storage/downloads/cushing-index.csv"
	minExpiry   = 72 * time.Hour
	entryWindow = time.Minute
	maxSyncAge  = 2 * time.Hour
)

var ny = func() *time.Location {
	z, e := time.LoadLocation("America/New_York")
	if e != nil {
		panic(e)
	}
	return z
}()
var errFeed = errors.New("Radar download failed. Check your connection or the Pelyr feed.")

type Observation struct {
	Captured, Available, Received time.Time
	KBbl                          float64
}
type Signal struct {
	Week                string
	Cutoff, Entry, Exit time.Time
	Previous, Latest    time.Time
	Delta               float64
	Side, Reason        string
	Frozen              bool
}

func eastern(d time.Time, h, m int) time.Time {
	y, mo, day := d.In(ny).Date()
	return time.Date(y, mo, day, h, m, 0, 0, ny)
}
func monday(t time.Time) time.Time {
	d := eastern(t, 0, 0)
	return d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
}
func sameDay(a, b time.Time) bool { return eastern(a, 0, 0).Equal(eastern(b, 0, 0)) }
func observed(y int, m time.Month, n int) time.Time {
	t := time.Date(y, m, n, 0, 0, 0, 0, ny)
	if t.Weekday() == time.Saturday {
		return t.AddDate(0, 0, -1)
	}
	if t.Weekday() == time.Sunday {
		return t.AddDate(0, 0, 1)
	}
	return t
}

// Both days are required. Preserve the equity-session clock used for the signal.
// A live exchange session check is separate from this recurring holiday calendar.
func holiday(t time.Time) bool {
	t = t.In(ny)
	y, m, d := t.Date()
	if t.Weekday() == time.Monday {
		if (m == 1 || m == 2) && d >= 15 && d <= 21 || m == 5 && d+7 > 31 || m == 9 && d <= 7 {
			return true
		}
	}
	for _, h := range []time.Time{observed(y, 1, 1), observed(y, 6, 19), observed(y, 7, 4), observed(y, 12, 25)} {
		if sameDay(h, t) {
			return true
		}
	}
	return false
}
func schedule(t time.Time) Signal {
	m := monday(t)
	tue := m.AddDate(0, 0, 1)
	closeHour := 16
	if tue.Month() == 12 && tue.Day() == 24 || tue.Month() == 7 && tue.Day() == 3 {
		closeHour = 13
	}
	s := Signal{Week: m.Format("2006-01-02"), Cutoff: m, Entry: eastern(m, 9, 30), Exit: eastern(tue, closeHour, 0)}
	if holiday(m) || holiday(tue) {
		s.Reason = "Holiday week. No new trade."
	}
	return s
}
func nextWeek(now time.Time) Signal {
	w := monday(now).AddDate(0, 0, 7)
	for schedule(w).Reason != "" {
		w = w.AddDate(0, 0, 7)
	}
	return schedule(w)
}

func downloadRadar() ([]byte, error) {
	client := http.Client{Timeout: 18 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Get(feedURL)
	if e != nil {
		return nil, errFeed
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errFeed
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil || len(b) >= 2<<20 {
		return nil, errFeed
	}
	return b, nil
}
func parseFeed(b []byte, received time.Time) ([]Observation, error) {
	bad := errors.New("Radar file has an invalid reading, duplicate timestamp or unknown format.")
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(b), "\ufeff")))
	rows, e := r.ReadAll()
	if e != nil || len(rows) < 3 || strings.Join(rows[0], ",") != "acq_time,available_at,kbbl" {
		return nil, bad
	}
	out := make([]Observation, 0, len(rows)-1)
	for _, row := range rows[1:] {
		a, e1 := time.Parse(time.RFC3339Nano, row[0])
		v, e2 := time.Parse(time.RFC3339Nano, row[1])
		n, e3 := strconv.ParseFloat(row[2], 64)
		if e1 != nil || e2 != nil || e3 != nil || a.After(received) || v.Before(a) || math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > 1e6 || len(out) > 0 && !a.After(out[len(out)-1].Captured) {
			return nil, bad
		}
		out = append(out, Observation{a.UTC(), v.UTC(), received.UTC(), n})
	}
	return out, nil
}

// Keep every revision with its actual local receipt time. A backfill never changes an earlier decision.
func mergeRadar(log []Observation, rows []Observation) []Observation {
	latest := map[int64]Observation{}
	for _, r := range log {
		latest[r.Captured.UnixNano()] = r
	}
	for _, r := range rows {
		last, ok := latest[r.Captured.UnixNano()]
		if ok && last.KBbl == r.KBbl && last.Available.Equal(r.Available) {
			continue
		}
		log = append(log, r)
	}
	return log
}
func asOf(log []Observation, cut time.Time) []Observation {
	current := map[int64]Observation{}
	for _, o := range log {
		if o.Received.Before(cut) && o.Available.Before(cut) && o.Captured.Before(cut) {
			k := o.Captured.UnixNano()
			if prev, ok := current[k]; !ok || o.Received.After(prev.Received) {
				current[k] = o
			}
		}
	}
	v := make([]Observation, 0, len(current))
	for _, x := range current {
		v = append(v, x)
	}
	sort.Slice(v, func(i, j int) bool { return v[i].Captured.Before(v[j].Captured) })
	return v
}
func decide(log []Observation, t time.Time) Signal {
	s := schedule(t)
	s.Frozen = true
	if s.Reason != "" {
		return s
	}
	stop := eastern(s.Cutoff.AddDate(0, 0, -3), 7, 0)
	r := asOf(log, s.Cutoff)
	i := sort.Search(len(r), func(i int) bool { return r[i].Captured.After(stop) })
	if i < 2 {
		s.Reason = "Two readings were not available by the Monday cutoff."
		return s
	}
	a, b := r[i-2], r[i-1]
	s.Previous = a.Captured
	s.Latest = b.Captured
	s.Delta = b.KBbl - a.KBbl
	gap := b.Captured.Sub(a.Captured)
	switch {
	case stop.Sub(b.Captured) >= 7*24*time.Hour:
		s.Reason = "Latest radar pass is too old for this week."
	case gap < 5*24*time.Hour || gap > 14*24*time.Hour:
		s.Reason = "Radar passes must be 5 to 14 days apart."
	case s.Delta < 0:
		s.Side = "BUY"
		s.Reason = "Storage fell. Long signal."
	case s.Delta > 0:
		s.Side = "SELL"
		s.Reason = "Storage rose. Short signal."
	default:
		s.Reason = "No change in storage."
	}
	return s
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
