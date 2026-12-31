package ui

import (
	"fmt"
	"time"
)

func messageText(plain bool, color int, body string) string {
	if color < 1 || color > len(inks) {
		return body
	}
	return paint(plain, inks[color-1], faces[color-1]+" "+body)
}

func messageLine(plain bool, color, number int, at int64, body, receipt string) string {
	stamp := "[unknown time]"
	if at > 0 {
		stamp = time.UnixMilli(at).Local().Format("2006-01-02 15:04:05")
	}
	text := paint(plain, muted, fmt.Sprintf("#%d %s ", number, stamp)) + messageText(plain, color, body)
	if receipt != "" {
		text += paint(plain, muted, "  "+receipt)
	}
	return text
}
