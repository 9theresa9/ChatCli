package ui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

var mdRule = regexp.MustCompile(`^:?-{3,}:?$`)

func tableCells(line string) []string {
	line = strings.TrimSpace(line)
	if len(line) < 3 || line[0] != '|' || line[len(line)-1] != '|' || strings.Contains(line, "\\|") {
		return nil
	}
	cells := strings.Split(line[1:len(line)-1], "|")
	if len(cells) < 2 || len(cells) > 12 {
		return nil
	}
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

// Align only simple pipe tables with a header rule. Bound the padded width
// so even a deliberately uneven table cannot amplify a short message.
func alignTables(lines []string) {
	for start := 0; start+1 < len(lines); start++ {
		header, rule := tableCells(lines[start]), tableCells(lines[start+1])
		if len(header) == 0 || len(rule) != len(header) {
			continue
		}
		valid := true
		for _, cell := range rule {
			if !mdRule.MatchString(cell) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		rows := [][]string{header, append([]string(nil), rule...)}
		for i := start + 2; i < len(lines); i++ {
			row := tableCells(lines[i])
			if len(row) != len(header) {
				break
			}
			rows = append(rows, row)
		}
		widths := make([]int, len(header))
		for _, row := range rows {
			for i, cell := range row {
				widths[i] = max(widths[i], ansi.StringWidth(cell))
			}
		}
		width := 1
		for _, w := range widths {
			width += w + 3
		}
		if width <= 160 {
			for i, row := range rows {
				for col, cell := range row {
					gap := widths[col] - ansi.StringWidth(cell)
					left := 0
					if strings.HasSuffix(rule[col], ":") {
						left = gap
						if strings.HasPrefix(rule[col], ":") {
							left = gap / 2
						}
					}
					row[col] = strings.Repeat(" ", left) + cell + strings.Repeat(" ", gap-left)
				}
				lines[start+i] = "| " + strings.Join(row, " | ") + " |"
			}
		}
		start += len(rows) - 1
	}
}
