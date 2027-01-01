package ui

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/extension"
)

func TestNotifyModes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var o Options
		if err := o.initAlerts(); err != nil {
			t.Fatal(err)
		}
		a := o.alerts
		bells, desktops := 0, 0
		a.attach(func(context.Context) error { bells++; return nil })
		a.desktop = func(context.Context) error { desktops++; return nil }
		emit := func(sent, room bool) {
			o.Extensions.Publish(t.Context(), extension.Message{ID: "private-id", Outgoing: sent, Room: room, At: time.Now()})
			synctest.Wait()
		}
		u := &console{alerts: a}
		if u.command("/notify") != "Notifications: off" {
			t.Fatal("default")
		}
		emit(false, false)
		l := &launch{alerts: a}
		l.route("/notify bell")
		if l.notice != "Notifications: bell" {
			t.Fatal(l.notice)
		}
		emit(true, false)
		if bells != 0 || desktops != 0 {
			t.Fatal("off or own message")
		}
		emit(false, false)
		emit(false, true)
		if bells != 1 {
			t.Fatal("burst", bells)
		}
		time.Sleep(5 * time.Second)
		emit(false, true)
		if bells != 2 {
			t.Fatal("cooldown", bells)
		}
		a.attach(nil)
		time.Sleep(5 * time.Second)
		emit(false, false)
		room := &roomUI{page: talking, editor: model{console: u}}
		room.Update(tea.PasteMsg{Content: "/notify desktop"})
		room.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if room.editor.overlay != "Notifications: desktop" {
			t.Fatal(room.editor.overlay)
		}
		for _, s := range []string{"/notify bad", "/notify off extra"} {
			if u.command(s) != notifyHelp {
				t.Fatal(s)
			}
		}
		emit(true, true)
		if desktops != 0 {
			t.Fatal("own room post")
		}
		emit(false, true)
		if u.command("/notify off") != "Notifications: off" {
			t.Fatal("toggle")
		}
		time.Sleep(5 * time.Second)
		emit(false, false)
		if bells != 2 || desktops != 1 {
			t.Fatal(bells, desktops)
		}
	})
}

func TestNotifyFailureIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var o Options
		if err := o.initAlerts(); err != nil {
			t.Fatal(err)
		}
		o.alerts.command("/notify desktop")
		calls := 0
		o.alerts.desktop = func(ctx context.Context) error {
			calls++
			switch calls {
			case 1:
				<-ctx.Done()
				return ctx.Err()
			case 2:
				return errors.New("sensitive error")
			case 3:
				panic("sensitive panic")
			}
			return nil
		}
		for i := range 4 {
			before := time.Now()
			o.Extensions.Publish(t.Context(), extension.Message{At: before})
			synctest.Wait()
			if time.Now() != before {
				t.Fatal("publish waited for notifier")
			}
			time.Sleep(6 * time.Second)
			synctest.Wait()
			if o.Extensions.Failures() != uint64(min(i+1, 3)) {
				t.Fatal("failure accounting", i)
			}
		}
		if calls != 4 {
			t.Fatal(calls)
		}
	})
}

func TestNotifySessionReattach(t *testing.T) {
	var s Session
	for i := range 2 {
		if err := s.Attach(Options{Dir: t.TempDir(), Bell: terminalBell}, func(m tea.Model) error {
			l := m.(*launcher)
			if i == 0 {
				l.route("/notify bell")
			}
			l.route("/notify")
			if l.notice != "Notifications: bell" {
				t.Fatal(l.notice)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if s.alerts.bell != nil {
			t.Fatal("retained detached terminal")
		}
	}
}
