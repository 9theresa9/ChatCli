package ui

import (
	"context"

	"golang.org/x/sys/windows"
)

// Use the system notification sound even when the terminal has detached.
func desktopNotice(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	beep := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBeep")
	if err := beep.Find(); err != nil {
		return err
	}
	ok, _, err := beep.Call(0x40) // MB_ICONINFORMATION
	if ok == 0 {
		return err
	}
	return nil
}
