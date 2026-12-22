// Build the dashboard from this checkout. This command doesn't start the
// service, register a login item, retrieve credentials or send orders.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func build(path string) error {
	cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-o", path, ".")
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOENV=off", "GOTOOLCHAIN=local", "GOOS="+runtime.GOOS,
		"GOARCH="+runtime.GOARCH, "GOWORK=off", "GOPROXY=off", "GOTELEMETRY=off")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func install(home, config string, compile func(string) error) (string, error) {
	if !filepath.IsAbs(home) || !filepath.IsAbs(config) {
		return "", errors.New("expected absolute home and configuration paths")
	}
	target := filepath.Join(home, "JacksonSatellite")
	state := filepath.Join(config, "JacksonSatellite")
	if _, err := os.Lstat(state); !os.IsNotExist(err) {
		return "", errors.New("a Jackson profile already exists or cannot be checked. Leave it in place and review it with the owner")
	}
	if err := os.Mkdir(target, 0700); err != nil {
		return "", fmt.Errorf("need a new JacksonSatellite folder, existing files were left alone: %w", err)
	}
	name := "jackson-satellite"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(target, name)
	if err := compile(binary); err != nil {
		// Only remove a directory we just made, and only if still empty.
		_ = os.Remove(target)
		return "", err
	}
	return binary, nil
}

func run() error {
	if len(os.Args) != 1 {
		return errors.New("from the dashboard directory, use go run ./cmd/install with no arguments")
	}
	info, err := os.ReadFile("go.mod")
	if err != nil || !strings.HasPrefix(string(info), "module jackson.local/satellite\n") {
		return errors.New("start from the dashboard directory")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	path, err := install(home, config, build)
	if err != nil {
		return err
	}
	fmt.Println("Built the dashboard at", path)
	fmt.Println("No service has started. Check --version and --strategy before opening it.")
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
