// Package launch opens the local dashboard in the operating system's browser.
package launch

import (
	"errors"
	"net/url"
	"os/exec"
	"time"
)

func OpenLocal(raw string) error {
	return openLocal(raw, openBrowser)
}

func OpenSetupPage(raw string) error {
	return openLocal(raw, openChrome)
}

// Only this fixed public settings page can be requested. No account details
// or dashboard URL are sent to Coinbase.
func OpenKeySettings() error {
	return openChrome("https://portal.cdp.coinbase.com/api-keys/secret")
}

func openLocal(raw string, launch func(string) error) error {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil {
		return errors.New("invalid local address")
	}
	return launch(raw)
}

// Some desktop helpers wait on a long-running GUI. Never terminate the GUI.
func start(cmd *exec.Cmd) error {
	if e := cmd.Start(); e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		return e
	case <-time.After(4 * time.Second):
		return nil
	}
}
