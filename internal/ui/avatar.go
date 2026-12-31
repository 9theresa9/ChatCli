package ui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const avatarFile = "companion.avatar"

func loadLook(dir string) appearance {
	var a appearance
	if json.Unmarshal(readLocal(dir, avatarFile, 96), &a) == nil && a.Shape >= 0 && a.Shape < len(sprites) && a.Color >= 0 && a.Color <= len(inks) {
		return a
	}
	// Import a previous device tint without creating or unlocking an identity.
	var legacy struct{ Color int }
	if json.Unmarshal(readLocal(dir, "profile.json", 65536), &legacy) == nil && legacy.Color >= 1 && legacy.Color <= len(inks) {
		return appearance{Color: legacy.Color}
	}
	return appearance{}
}

func (l *launch) avatarKey(k tea.KeyPressMsg) {
	a := &l.preview
	l.notice = ""
	switch k.Code {
	case tea.KeyEsc:
		l.picking = false
	case tea.KeyUp:
		a.Shape = (a.Shape + len(sprites) - 1) % len(sprites)
	case tea.KeyDown:
		a.Shape = (a.Shape + 1) % len(sprites)
	case tea.KeyRight:
		a.Color = a.tint()%len(inks) + 1
	case tea.KeyLeft:
		a.Color = (a.tint()+len(inks)-2)%len(inks) + 1
	case tea.KeyEnter:
		if l.digits != "" {
			i, _ := strconv.Atoi(l.digits)
			if i < 1 || i > len(inks) {
				l.notice = "Choose 1 to 10"
				l.digits = ""
				return
			}
			a.Color = i
		}
		data, _ := json.Marshal(a)
		if storeLocal(l.dir, avatarFile, string(data)) != nil {
			l.notice = "Could not save avatar"
			return
		}
		l.look = *a
		l.picking = false
		l.notice = "Avatar selected. Saved locally."
	case tea.KeyBackspace:
		if len(l.digits) > 0 {
			l.digits = l.digits[:len(l.digits)-1]
		}
		return
	default:
		if strings.EqualFold(k.Text, "a") {
			a.Color = 0
			break
		}
		for _, r := range k.Text {
			if r >= '0' && r <= '9' && len(l.digits) < 3 {
				l.digits += string(r)
			}
		}
		return
	}
	l.digits = ""
}
func (l *launch) avatarView(w, h int) tea.View {
	a := l.preview
	if n, _ := strconv.Atoi(l.digits); n > 0 && n <= len(inks) {
		a.Color = n
	}
	lines := make([]string, h)
	put := func(i int, s string) {
		if i >= 0 && i < h {
			lines[i] = "  " + s
		}
	}
	label := fmt.Sprintf("%s  %d/%d", sprites[a.Shape].name, a.Shape+1, len(sprites))
	tint := fmt.Sprintf("Color %d", a.tint())
	if a.Color == 0 {
		tint += " (auto)"
	}
	keys := "↑ ↓ shape   ← → color   A auto"
	if l.plain {
		keys = "Up/Down shape   Left/Right color   A auto"
	}
	if w < 46 {
		keys = "Up/Dn shape L/R color A auto"
	}
	if h >= 14 {
		put(0, paint(l.plain, sky, "Choose an avatar"))
		art := a.portrait(l.plain)
		if big := portraits[sprites[a.Shape].name]; big != nil && !l.plain && w >= 34 && h >= 24 {
			art = a.blocks(big, 30)
		}
		for i, s := range art {
			put(2+i+max(0, (h-9-len(art))/2), s)
		}
		put(h-5, paint(l.plain, a.ink(), label)+"   "+tint)
	} else {
		put(0, a.face(l.plain)+"  "+label)
		put(1, tint)
	}
	if h >= 18 && w >= 48 {
		var palette strings.Builder
		for i := 1; i <= len(inks); i++ {
			text := fmt.Sprintf(" %2d ", i)
			if a.tint() == i {
				text = fmt.Sprintf("[%2d]", i)
			}
			palette.WriteString(paint(l.plain, appearance{Color: i}.ink(), text))
		}
		put(h-6, palette.String())
	}
	put(h-4, keys)
	put(h-3, "Enter save   Esc cancel")
	if l.notice != "" {
		put(h-2, l.notice)
	} else if l.digits != "" {
		put(h-2, "Color > "+l.digits)
	}
	return canvas(lines, w, l.plain)
}
