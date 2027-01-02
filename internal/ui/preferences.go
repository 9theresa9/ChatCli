package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const preferencesFile = "preferences.json"

// Only non-secret startup choices are available before a vault is unlocked.
type preferences struct {
	Notifications string
	LockMinutes   int
	Language      string
}

func (p *idleLock) load(dir string, a *alerts) error {
	p.dir, p.alerts = dir, a
	p.language = "en"
	if dir == "" {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(dir, preferencesFile)); os.IsNotExist(err) {
		return nil
	}
	var v preferences
	if json.Unmarshal(readLocal(dir, preferencesFile, 1024), &v) != nil || v.LockMinutes < 0 || v.LockMinutes > 1440 ||
		(v.Notifications != "bell" && v.Notifications != "desktop" && v.Notifications != "off") ||
		(v.Language != "en" && v.Language != "zh") {
		return errors.New("Cannot read preferences.json. Check or remove the file before unlocking.")
	}
	p.language = v.Language
	p.interval = time.Duration(v.LockMinutes) * time.Minute
	a.mode = v.Notifications
	return nil
}

func (p *idleLock) settings(f []string) string {
	if p == nil || p.alerts == nil || p.dir == "" {
		return "Settings unavailable."
	}
	p.alerts.mu.Lock()
	v := preferences{p.alerts.mode, int(p.interval / time.Minute), p.language}
	p.alerts.mu.Unlock()
	switch strings.Join(f, " ") {
	case "/settings":
		return fmt.Sprintf("Notifications %s · Auto-lock %d min · Language %s\n/settings save · /settings reset", v.Notifications, v.LockMinutes, v.Language)
	case "/settings reset":
		if err := os.Remove(filepath.Join(p.dir, preferencesFile)); err != nil && !os.IsNotExist(err) {
			return "Could not reset preferences."
		}
		return "Next start uses defaults. Current settings unchanged."
	case "/settings save":
		data, err := json.Marshal(v)
		if err != nil || storeLocal(p.dir, preferencesFile, string(data)) != nil {
			return "Could not save preferences."
		}
		return "Preferences saved for next start."
	}
	return "Use /settings [save|reset]"
}
