package ui

import (
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

type codeDraft struct {
	scope, text string
}

const codeHelp = "/code LANG snippet   /codefile LANG ABSOLUTE_PATH   /bundle LANG PATH1 | PATH2\n/codeconfirm   /codecancel   /copy N   /codeview N [start]   /comment N LINE text   /snippets [end]"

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
	case "/code", "/codefile", "/bundle":
	default:
		return "", false
	}
	u.pendingCode = nil
	lang, body, ok := strings.Cut(strings.TrimSpace(args), " ")
	if scope == "" || !ok || !language.MatchString(lang) {
		return codeHelp, true
	}
	if cmd != "/code" {
		snapshot, err := readCode(body, cmd == "/bundle")
		if err != nil {
			return err.Error(), true
		}
		body = snapshot
	}
	text := "[code " + lang + "] " + strconv.Quote(body)
	if len(text) > network.MaxText || !safeCode(body) {
		return "Use printable UTF-8 code, tabs or line breaks, up to 128 lines and 4096 encoded bytes.", true
	}
	if cmd != "/code" {
		u.pendingCode = &codeDraft{scope, text}
		return drawCode("", lang, body, u.plain, false) + "\nPreview only. /codeconfirm sends the whole snapshot. /codecancel discards it.", true
	}
	if err := send(text); err != nil {
		return err.Error(), true
	}
	return "Code saved.", true
}

// Bundle headers count toward the same wire and line limits as source.
// Only the basename is included. Never turn a peer's text back into a path.
func readCode(arg string, bundle bool) (string, error) {
	paths := []string{arg}
	if bundle {
		paths = strings.Split(arg, "|")
		if len(paths) < 2 || len(paths) > 4 {
			return "", errors.New("Bundle 2 to 4 absolute paths separated by |.")
		}
	}
	var body strings.Builder
	var names []string
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if len(path) >= 2 && (path[0] == '"' || path[0] == '\'') && path[0] == path[len(path)-1] {
			path = path[1 : len(path)-1]
		}
		if !filepath.IsAbs(path) {
			return "", errors.New("Use absolute code file paths.")
		}
		name, raw, err := transfer.ReadSource(path)
		if err != nil {
			return "", err
		}
		if body.Len()+len(raw) > network.MaxText {
			clear(raw)
			return "", errors.New("Code files too large. Use /send.")
		}
		source := strings.ReplaceAll(string(raw), "\r\n", "\n")
		clear(raw)
		if bundle {
			for _, prior := range names {
				if strings.EqualFold(prior, name) {
					return "", errors.New("Use distinct file names in one bundle.")
				}
			}
			names = append(names, name)
			if body.Len() != 0 && !strings.HasSuffix(body.String(), "\n") {
				body.WriteByte('\n')
			}
			body.WriteString("=== " + name + " ===\n")
		}
		body.WriteString(source)
	}
	return body.String(), nil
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
		if i <= 0 || !textsafe.Printable(text[:i], 96) || len([]rune(text[:i])) > 24 || strings.Contains(text[:i], ": ") {
			return "", "", "", false
		}
		prefix, text = text[:i+2], text[i+2:]
	}
	header, quoted, ok := strings.Cut(text[6:], "] ")
	if len(text) > network.MaxText || !ok || !language.MatchString(header) {
		return "", "", "", false
	}
	body, err := strconv.Unquote(quoted)
	if err != nil || !safeCode(body) || strconv.Quote(body) != quoted {
		return "", "", "", false
	}
	return prefix, header, body, true
}

// Color only recognized tokens. All escape sequences come from the palette.
var codeTokens = regexp.MustCompile(`"([^"\\]|\\.)*"|'([^'\\]|\\.)*'|//.*|#[^\n]*|\b(func|function|package|import|from|export|var|const|static|return|if|elif|else|for|in|range|while|type|struct|interface|switch|case|break|continue|defer|class|def|let|fn|impl|match|pub|use|try|except|catch|throw|async|await|go|chan|select|map|new|void|int|float|string|bool|true|false|True|False|nil|null|None|0x[0-9a-fA-F]+|[0-9]+)\b`)

// Keep the literal Markdown delimiters visible and never emit links or
// controls from a peer. Plain terminals retain the exact source.
var inlineMarkup = regexp.MustCompile("\x60[^\x60]+\x60|\\*\\*[^*]+\\*\\*|~~[^~]+~~")

func renderCode(text string, plain bool) string {
	prefix, lang, body, ok := parseCode(text)
	if !ok {
		text = strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return '�'
			}
			return r
		}, text)
		if plain {
			return text
		}
		return renderInline(text)
	}
	return drawCode(prefix, lang, body, plain, true)
}

// The normal transcript folds long blocks. Always preview the full snapshot
// before confirmation, even if the terminal viewport is smaller than it.
func drawCode(prefix, lang, body string, plain, fold bool) string {
	lines := codeLines(lang, body, plain)
	tail := ""
	if fold && len(lines) > codePage {
		tail = "\n… " + strconv.Itoa(len(lines)-codePage) + " more lines · /codeview N 9"
		lines = lines[:codePage]
	}
	return prefix + paint(plain, iris, "["+lang+"]") + "\n| " + strings.Join(lines, "\n| ") + tail
}

func codeLines(lang, body string, plain bool) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\t", "    "), "\n")
	lang = strings.ToLower(lang)
	if lang == "markdown" || lang == "md" {
		alignTables(lines)
	}
	if plain {
		return lines
	}
	for i, line := range lines {
		if line == "" {
			continue
		}
		switch lang {
		case "diff", "patch":
			color := muted
			switch {
			case strings.HasPrefix(line, "@@"):
				color = iris
			case line[0] == '+':
				color = 122
			case line[0] == '-':
				color = 203
			}
			lines[i] = paint(false, color, line)
		case "md", "markdown":
			lines[i] = renderInline(line)
		default:
			lines[i] = codeTokens.ReplaceAllStringFunc(line, func(token string) string {
				color := sky
				switch token[0] {
				case '#', '/':
					color = muted
				case '\'', '"':
					color = 122
				default:
					if token[0] >= '0' && token[0] <= '9' {
						color = 221
					}
				}
				return paint(false, color, token)
			})
		}
	}
	return lines
}

func copyText(text string) error {
	if _, _, body, ok := parseCode(text); ok {
		text = body
	}
	return writeClipboard(text)
}

func renderInline(text string) string {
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
