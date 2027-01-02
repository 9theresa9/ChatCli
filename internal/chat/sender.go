package chat

import (
	"strconv"
	"strings"
)

// Keep the original signed Text wire layout. A sender label is a claim
// by the verified author, never a substitute for their device ID.
const senderPrefix = "[sender "

func RoomText(name, body string) string {
	if !validLabel(name) {
		name = ""
	}
	if name == "" && !strings.HasPrefix(body, senderPrefix) && !strings.HasPrefix(body, "[reply #") {
		return body
	}
	return senderPrefix + strconv.Quote(name) + "] " + body
}

// Only decode a canonical label, optionally after a real reply header.
// Legacy "Name: text" stays searchable as text, never as attribution.
func displayPost(text string) (string, string) {
	_, body := SplitQuote(text)
	rest, ok := strings.CutPrefix(body, senderPrefix)
	if !ok {
		return "", text
	}
	quoted, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return "", text
	}
	name, err := strconv.Unquote(quoted)
	content, ok := strings.CutPrefix(rest[len(quoted):], "] ")
	if err != nil || !ok || !validLabel(name) || strconv.Quote(name) != quoted {
		return "", text
	}
	if name != "" {
		content = name + ": " + content
	}
	return name, text[:len(text)-len(body)] + content
}
