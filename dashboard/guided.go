package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// The guide only needs to know which control to show. Decode an allowlist of
// fields. Never print the profile, balance, file path, session, or key material.
type setupSnapshot struct {
	Strategy  string    `json:"strategy"`
	Version   string    `json:"version"`
	Checked   time.Time `json:"checked_at"`
	Live      bool      `json:"live"`
	Offline   bool      `json:"offline"`
	Connected bool      `json:"connected"`
	Trade     bool      `json:"has_trade"`
	Broker    bool      `json:"broker_runtime"`
	Linked    bool      `json:"local_key_linked"`
	Previewed bool      `json:"previewed"`
	Fault     bool      `json:"fault"`
}

func nextSetupStep(raw []byte, now time.Time) (string, error) {
	var s setupSnapshot
	if json.Unmarshal(raw, &s) != nil || s.Strategy != strategyID || (s.Version != "0.1.0" && s.Version != version) ||
		s.Offline || s.Checked.IsZero() || s.Checked.After(now) || now.Sub(s.Checked) > 2*time.Minute {
		return "", errors.New("the setup status is unavailable or out of date")
	}
	switch {
	case s.Fault:
		return "check_dashboard", nil
	case s.Trade && !s.Live:
		return "managing_exit", nil
	case s.Live:
		return "already_active", nil
	case !s.Broker:
		return "check_node", nil
	case s.Connected && s.Previewed:
		return "review_schedule", nil
	case s.Connected:
		return "review_amount", nil
	case s.Linked:
		return "reconnect", nil
	case s.Version == "0.1.0":
		return "link_existing", nil
	default:
		return "link", nil
	}
}

func guidedSetup(dir, addr string, open bool, launchLocal func(string) error, settings func() error) error {
	session := filepath.Join(dir, "session")
	if !existing(addr, session, nil) {
		return errors.New("could not confirm a running Jackson dashboard")
	}
	b, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if err != nil {
		return errors.New("no current setup status")
	}
	step, err := nextSetupStep(b, time.Now())
	if err != nil {
		return err
	}
	if !open {
		fmt.Println(step)
		return nil
	}
	if step != "link" && step != "link_existing" {
		return errors.New("a new key is not the next step; check the local dashboard")
	}
	if !existing(addr, session, launchLocal) {
		return errors.New("could not open the verified dashboard in Google Chrome; use --open-dashboard to open it in your default browser")
	}
	if settings() != nil {
		return errors.New("use Open key settings on the local dashboard")
	}
	fmt.Println("Requested the dashboard and Coinbase key settings in Chrome.")
	return nil
}
