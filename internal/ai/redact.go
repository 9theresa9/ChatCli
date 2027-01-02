package ai

import (
	"regexp"
	"strings"
)

// Best effort only. Drop everything after a credential label, since the
// value may include whitespace, quotes or escaped source text.
var sensitive = regexp.MustCompile("(?i)" + strings.Join([]string{
	`-----BEGIN [A-Z ]*PRIVATE KEY-----.*`,
	`["']?(?:authorization|api[ _-]?key|password|passphrase|passwd|secret|access[ _-]?token|token|密码|密钥|令牌|验证码)["'\s\\]*(?:[:=：]|\bis\b).*`,
	`\bbearer\s+\S+`,
	`(?:https?|ftp)://\S+`,
	`[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}`,
	`(?:sk[-_]|github_pat_|gh[pousr]_|xox[baprs]-)[A-Z0-9._-]+`,
	`[A-Z0-9_/-]{32,}`,
	`(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?::[0-9]+)?`,
	`\+?[0-9][0-9() -]{7,}[0-9]`,
}, "|"))

func Redact(s string) string {
	return sensitive.ReplaceAllString(s, "[redacted]")
}
