package ui

import "testing"

func TestMaintenanceUsage(t *testing.T) {
	for _, args := range [][]string{{"backup"}, {"restore", "path", "passphrase"}, {"check", "room", "100"}, {"passwd", "room", "0"}, {"passwd", "wrong"}} {
		if handled, err := Maintenance(t.TempDir(), args); !handled || err == nil {
			t.Fatalf("accepted malformed maintenance command %v", args)
		}
	}
	if handled, err := Maintenance(t.TempDir(), []string{"start"}); handled || err != nil {
		t.Fatal("captured unrelated command")
	}
}
