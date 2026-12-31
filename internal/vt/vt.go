// Package vt is a tiny terminal emulator for tests and screenshots. It
// understands exactly what SCIS sends: cursor moves (CSI r;c H), SGR colors
// (38;5;n / 48;5;n, bold, underline, blink, reverse), clear screen and
// cursor show/hide.
package vt

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const Rows, Cols = 24, 80

type Cell struct {
	Ch                              rune
	FG, BG                          int
	Bold, Underline, Blink, Reverse bool
}

type Screen struct {
	mu       sync.Mutex
	cells    [Rows][Cols]Cell
	row, col int
	cur      Cell
	pending  []byte
}

func New() *Screen {
	s := &Screen{}
	s.cur = Cell{Ch: ' ', FG: 15, BG: 0}
	s.clear()
	return s
}

func (s *Screen) clear() {
	for r := range s.cells {
		for c := range s.cells[r] {
			s.cells[r][c] = Cell{Ch: ' ', FG: s.cur.FG, BG: s.cur.BG}
		}
	}
}

// Write feeds output bytes (implements io.Writer).
func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := append(s.pending, p...)
	s.pending = nil
	i := 0
	for i < len(data) {
		b := data[i]
		if b == 0x1b {
			n, ok := s.escape(data[i:])
			if !ok {
				s.pending = append([]byte{}, data[i:]...)
				break
			}
			i += n
			continue
		}
		switch b {
		case '\r':
			s.col = 0
			i++
			continue
		case '\n':
			if s.row < Rows-1 {
				s.row++
			}
			i++
			continue
		case '\a', 0:
			i++
			continue
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && !utf8.FullRune(data[i:]) {
			s.pending = append([]byte{}, data[i:]...)
			break
		}
		if s.row < Rows && s.col < Cols {
			c := s.cur
			c.Ch = r
			s.cells[s.row][s.col] = c
		}
		s.col++
		i += size
	}
	return len(p), nil
}

func (s *Screen) escape(d []byte) (int, bool) {
	if len(d) < 2 {
		return 0, false
	}
	if d[1] != '[' {
		return 2, true
	}
	j := 2
	for j < len(d) && (d[j] < 0x40 || d[j] > 0x7e) {
		j++
	}
	if j >= len(d) {
		return 0, false
	}
	params, final := string(d[2:j]), d[j]
	switch final {
	case 'H':
		r, c := 1, 1
		if params != "" {
			parts := strings.Split(params, ";")
			r, _ = strconv.Atoi(parts[0])
			if len(parts) > 1 {
				c, _ = strconv.Atoi(parts[1])
			}
		}
		s.row, s.col = r-1, c-1
	case 'J':
		s.clear()
	case 'm':
		s.sgr(params)
	}
	return j + 1, true
}

func (s *Screen) sgr(p string) {
	parts := strings.Split(p, ";")
	for i := 0; i < len(parts); i++ {
		switch parts[i] {
		case "", "0":
			s.cur = Cell{Ch: ' ', FG: 15, BG: 0}
		case "1":
			s.cur.Bold = true
		case "4":
			s.cur.Underline = true
		case "5":
			s.cur.Blink = true
		case "7":
			s.cur.Reverse = true
		case "38", "48":
			if i+2 < len(parts) && parts[i+1] == "5" {
				n, _ := strconv.Atoi(parts[i+2])
				if parts[i] == "38" {
					s.cur.FG = n
				} else {
					s.cur.BG = n
				}
				i += 2
			}
		}
	}
}

// Text returns one row (1-based) as plain text.
func (s *Screen) Text(row int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, c := range s.cells[row-1] {
		b.WriteRune(c.Ch)
	}
	return strings.TrimRight(b.String(), " ")
}

// Dump returns the whole screen as text.
func (s *Screen) Dump() string {
	var b strings.Builder
	for r := 1; r <= Rows; r++ {
		b.WriteString(s.Text(r))
		b.WriteByte('\n')
	}
	return b.String()
}

func (s *Screen) Cell(row, col int) Cell {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cells[row-1][col-1]
}

// xterm 256-color index to hex.
func color(n int) string {
	base := []string{"000000", "800000", "008000", "808000", "000080", "800080", "008080", "c0c0c0",
		"808080", "ff0000", "00ff00", "ffff00", "0000ff", "ff00ff", "00ffff", "ffffff"}
	switch {
	case n < 16:
		return base[n]
	case n < 232:
		n -= 16
		lv := []int{0, 95, 135, 175, 215, 255}
		return fmt.Sprintf("%02x%02x%02x", lv[n/36], lv[(n/6)%6], lv[n%6])
	default:
		g := 8 + (n-232)*10
		return fmt.Sprintf("%02x%02x%02x", g, g, g)
	}
}

// HTML renders the screen as a standalone page (for screenshots).
func (s *Screen) HTML(title string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>` + html.EscapeString(title) + `</title><style>
body{margin:0;background:#111;}
pre{margin:0;padding:14px;display:inline-block;font:18px/1.25 "DejaVu Sans Mono","Courier New",monospace;}
span{display:inline-block;height:1.25em;vertical-align:top}
span.u{text-decoration:underline}
</style></head><body><pre>`)
	for r := 0; r < Rows; r++ {
		for c := 0; c < Cols; c++ {
			cell := s.cells[r][c]
			fg, bg := cell.FG, cell.BG
			if cell.Reverse {
				fg, bg = bg, fg
			}
			style := fmt.Sprintf("color:#%s;background:#%s", color(fg), color(bg))
			if cell.Bold {
				style += ";font-weight:bold"
			}
			cls := ""
			if cell.Underline {
				cls = ` class="u"`
			}
			b.WriteString(fmt.Sprintf(`<span%s style="%s">%s</span>`, cls, style, html.EscapeString(string(cell.Ch))))
		}
		b.WriteByte('\n')
	}
	b.WriteString("</pre></body></html>\n")
	return b.String()
}
