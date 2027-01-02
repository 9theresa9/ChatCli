package ui

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

type codeDraft struct {
	scope, text string
}

const codeHelp = "/code LANG snippet   /codefile LANG ABSOLUTE_PATH   /codeconfirm   /codecancel   /copy N"

var language = regexp.MustCompile(`^[a-zA-Z0-9_+.#-]{1,20}$`)

func (u *console) codeBlock(line, scope string, send func(string) error) (string, bool) {
	cmd, args, _ := strings.Cut(line, " ")
	switch cmd {
	case "/codecancel":
		u.pendingCode = nil
		return "Code preview cleared.", true
	case "/codeconfirm":
		draft := u.pendingCode
		u.pendingCode = nil
		if draft == nil || scope == "" || draft.scope != scope || args != "" {
			return "Preview a code file in this conversation first.", true
		}
		if err := send(draft.text); err != nil {
			return err.Error(), true
		}
		return "Code saved.", true
	case "/code", "/codefile":
	default:
		return "", false
	}
	u.pendingCode = nil
	lang, body, ok := strings.Cut(strings.TrimSpace(args), " ")
	if scope == "" || !ok || !language.MatchString(lang) {
		return codeHelp, true
	}
	if cmd == "/codefile" {
		body = strings.TrimSpace(body)
		if len(body) >= 2 && (body[0] == '"' || body[0] == '\'') && body[0] == body[len(body)-1] {
			body = body[1 : len(body)-1]
		}
		if !filepath.IsAbs(body) {
			return codeHelp, true
		}
		_, raw, err := transfer.ReadSource(body)
		if err != nil {
			return err.Error(), true
		}
		defer clear(raw)
		if len(raw) > network.MaxText {
			return "Code file too large. Use /send.", true
		}
		body = strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	text := "[code " + lang + "] " + strconv.Quote(body)
	if len(text) > network.MaxText || !safeCode(body) {
		return "Use printable UTF-8 code, tabs or line breaks, up to 128 lines and 4096 encoded bytes.", true
	}
	if cmd == "/codefile" {
		u.pendingCode = &codeDraft{scope, text}
		return renderCode(text, u.plain) + "\nPreview only. /codeconfirm sends the whole file. /codecancel discards it.", true
	}
	if err := send(text); err != nil {
		return err.Error(), true
	}
	return "Code saved.", true
}

func safeCode(s string) bool {
	return strings.Count(s, "\n") < 128 && textsafe.Printable(strings.NewReplacer("\n", " ", "\t", " ").Replace(s), network.MaxText)
}

// The signed wire text stays printable. Decode only a complete canonical
// literal, and reject terminal control characters even inside quoted escapes.
func parseCode(text string) (string, string, string, bool) {
	prefix := ""
	if !strings.HasPrefix(text, "[code ") {
		i := strings.Index(text, ": [code ")
		if i <= 0 || i > 96 || len([]rune(text[:i])) > 24 || strings.Contains(text[:i], ": ") {
			return "", "", "", false
		}
		prefix, text = text[:i+2], text[i+2:]
	}
	header, quoted, ok := strings.Cut(text[6:], "] ")
	if !ok || !language.MatchString(header) {
		return "", "", "", false
	}
	body, err := strconv.Unquote(quoted)
	if err != nil || !safeCode(body) || strconv.Quote(body) != quoted {
		return "", "", "", false
	}
	return prefix, header, body, true
}

// Color only recognized tokens. All escape sequences come from the palette.
var codeTokens = regexp.MustCompile(`"([^"\\]|\\.)*"|'([^'\\]|\\.)*'|//.*|#[^\n]*|\b(func|package|import|var|const|return|if|else|for|range|while|type|struct|interface|switch|case|break|continue|defer|class|def|let|fn|int|string|bool|true|false|nil|null|None|[0-9]+)\b`)

// Keep the literal Markdown delimiters visible and never emit links or
// controls from a peer. Plain terminals retain the exact source.
var inlineMarkup = regexp.MustCompile("\x60[^\x60]+\x60|\\*\\*[^*]+\\*\\*|~~[^~]+~~")

func renderCode(text string, plain bool) string {
	prefix, lang, body, ok := parseCode(text)
	if !ok {
		if plain {
			return text
		}
		return inlineMarkup.ReplaceAllStringFunc(text, func(s string) string {
			ink := iris
			switch s[0] {
			case 96:
				ink = sky
			case '~':
				ink = muted
			}
			return paint(false, ink, s)
		})
	}
	body = strings.ReplaceAll(body, "\t", "    ")
	if !plain {
		body = codeTokens.ReplaceAllStringFunc(body, func(token string) string {
			color := sky
			switch token[0] {
			case '#', '/':
				color = muted
			case '\'', '"':
				color = 122
			}
			return paint(false, color, token)
		})
	}
	return prefix + paint(plain, iris, "["+lang+"]") + "\n| " + strings.ReplaceAll(body, "\n", "\n| ")
}

func copyText(text string) error {
	if _, _, body, ok := parseCode(text); ok {
		text = body
	}
	return writeClipboard(text)
}
