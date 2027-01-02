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
	if name == "" && !strings.HasPrefix(body, senderPrefix) && !strings.HasPrefix(body, "[reply #") && !strings.HasPrefix(body, changePrefix) && !strings.HasPrefix(body, roomToolPrefix) {
		return body
	}
	return senderPrefix + strconv.Quote(name) + "] " + body
}

func displayPost(text string) (string, string) {
	_, body := SplitQuote(text)
	name, content := displayBody(body)
	return name, text[:len(text)-len(body)] + content
}

// Decode only after splitting the wire quote. An empty sender label
// escapes a literal header, which must not be parsed again.
func displayBody(body string) (string, string) {
	rest, ok := strings.CutPrefix(body, senderPrefix)
	if !ok {
		return "", body
	}
	quoted, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return "", body
	}
	name, err := strconv.Unquote(quoted)
	content, ok := strings.CutPrefix(rest[len(quoted):], "] ")
	if err != nil || !ok || !validLabel(name) || strconv.Quote(name) != quoted {
		return "", body
	}
	if name != "" {
		content = name + ": " + content
	}
	return name, content
}
