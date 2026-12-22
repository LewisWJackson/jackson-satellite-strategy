package main

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

func hide(c *exec.Cmd) {}
func secret(op string, blob []byte) ([]byte, error) {
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	args := []string{op}
	if op == "store" {
		args = append(args, "--label=Jackson Satelite Strategy")
	}
	args = append(args, "application", "local.jackson.satellite.cushing", "account", "coinbase-cdp-v1")
	c := exec.CommandContext(ctx, "/usr/bin/secret-tool", args...)
	c.Stdin = bytes.NewReader(blob)
	v, e := c.Output()
	if e != nil {
		return nil, errVault
	}
	return v, nil
}
func vaultWrite(dir string, v []byte) error { _, e := secret("store", v); return e }
func vaultRead(dir string) ([]byte, error)  { return secret("lookup", nil) }
func vaultDelete(dir string) error          { _, e := secret("clear", nil); return e }
