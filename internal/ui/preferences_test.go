package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOptInPreferences(t *testing.T) {
	dir := t.TempDir()
	o := Options{Dir: dir, idle: &idleLock{}}
	if err := o.initAlerts(); err != nil {
		t.Fatal(err)
	}
	o.alerts.command("/notify desktop")
	o.idle.command("/autolock 7")
	path := filepath.Join(dir, preferencesFile)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("saved without consent")
	}
	o.idle.command("/settings save")
	fresh := Options{Dir: dir, idle: &idleLock{}}
	if err := fresh.initAlerts(); err != nil || fresh.idle.interval != 7*time.Minute || fresh.alerts.mode != "desktop" {
		t.Fatal("reload", err)
	}
	o.idle.command("/settings reset")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("not reset")
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := fresh.initAlerts(); err == nil {
		t.Fatal("invalid settings ignored")
	}
}
