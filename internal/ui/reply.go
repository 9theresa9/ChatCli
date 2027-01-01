package ui

import (
	"errors"
	"strconv"
	"strings"
)

const replyHelp = "/reply N message   Quote local message #N from /history."

func parseReply(line string) (int, string, bool) {
	args := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "/reply"))
	number, body, ok := strings.Cut(args, " ")
	n, err := strconv.ParseUint(number, 10, strconv.IntSize-1)
	body = strings.TrimSpace(body)
	return int(n), body, ok && err == nil && n > 0 && body != ""
}

func (u *console) reply(line string) (string, error) {
	n, body, ok := parseReply(line)
	if !ok {
		return "", errors.New(replyHelp)
	}
	return u.Reply(n, body)
}
