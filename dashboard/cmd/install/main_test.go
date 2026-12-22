package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallInFreshHome(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	n := 0
	buildStub := func(path string) error { n++; return os.WriteFile(path, []byte("fixture"), 0700) }
	path, err := install(home, config, buildStub)
	if err != nil || filepath.Dir(path) != filepath.Join(home, "JacksonSatellite") {
		t.Fatal(path, err)
	}
	if _, err = install(home, config, buildStub); err == nil || n != 1 {
		t.Fatal("would overwrite existing installation")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "fixture" {
		t.Fatal("original changed")
	}
}
func TestExistingProfile(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(config, "JacksonSatellite"), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := install(home, config, func(string) error { t.Fatal("should not build over a profile"); return nil })
	if err == nil {
		t.Fatal("existing state undetected")
	}
}
func TestBuildFailure(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	path, err := install(home, config, func(string) error { return errors.New("compile failed") })
	if err == nil || path != "" {
		t.Fatal("false success")
	}
	if _, err := os.Stat(filepath.Join(home, "JacksonSatellite")); !os.IsNotExist(err) {
		t.Fatal("left an empty install folder")
	}
}
