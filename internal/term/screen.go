// Package term is the SCIS screen engine: an 80x24 character-cell screen,
// keyboard decoding, numbered-field forms with CHANGE WHICH LINE, drop-down
// pickers and numbered menus. It talks to any io.Reader/io.Writer pair, so
// the same code serves SSH sessions and tests.
package term

import (
	"fmt"
	"io"
	"strings"
)

const (
	Rows = 24
	Cols = 80
)

// Screen rows (1-based, as the spec numbers them).
const (
	RowTitle   = 1
	RowHeader  = 2
	RowRuleTop = 3
	RowBodyTop = 4
	RowBodyEnd = 20
	RowRuleBot = 21
	RowMessage = 22
	RowPrompt  = 23
	RowKeys    = 24
)

// Attr is a cell's look. Colors are xterm-256 indexes; -1 means "theme default".
type Attr struct {
	FG, BG    int
	Bold      bool
	Reverse   bool
	Blink     bool
	Underline bool
}

type cell struct {
	ch rune
	a  Attr
}

// Screen is an in-memory 80x24 grid that is flushed to the terminal as ANSI.
type Screen struct {
	w          io.Writer
	theme      Theme
	cells      [Rows][Cols]cell
	curRow     int // 1-based
	curCol     int // 1-based
	hideCursor bool
}

func NewScreen(w io.Writer, theme Theme) *Screen {
	s := &Screen{w: w, theme: theme}
	s.Clear()
	return s
}

func (s *Screen) Theme() Theme { return s.theme }

// SetTheme switches colors (after logon picks the environment). Cells keep
// their roles because the next Begin repaints everything.
func (s *Screen) SetTheme(t Theme) { s.theme = t }

// Clear fills the screen with the theme background.
func (s *Screen) Clear() {
	for r := 0; r < Rows; r++ {
		for c := 0; c < Cols; c++ {
			s.cells[r][c] = cell{' ', s.theme.Normal}
		}
	}
	s.curRow, s.curCol = RowPrompt, 1
}

// ClearRows blanks rows from..to inclusive (1-based).
func (s *Screen) ClearRows(from, to int) {
	for r := from; r <= to; r++ {
		if r < 1 || r > Rows {
			continue
		}
		for c := 0; c < Cols; c++ {
			s.cells[r-1][c] = cell{' ', s.theme.Normal}
		}
	}
}

// Put writes text at row/col (1-based) with an attribute, clipped at column 80.
func (s *Screen) Put(row, col int, text string, a Attr) {
	if row < 1 || row > Rows {
		return
	}
	c := col
	for _, ch := range text {
		if c > Cols {
			break
		}
		if c >= 1 {
			s.cells[row-1][c-1] = cell{ch, a}
		}
		c++
	}
}

// Fill writes n copies of ch.
func (s *Screen) Fill(row, col, n int, ch rune, a Attr) {
	s.Put(row, col, strings.Repeat(string(ch), n), a)
}

// Text returns the plain text of a row (1-based), for tests and logs.
func (s *Screen) Text(row int) string {
	var b strings.Builder
	for c := 0; c < Cols; c++ {
		b.WriteRune(s.cells[row-1][c].ch)
	}
	return strings.TrimRight(b.String(), " ")
}

// AttrAt returns the attribute at a cell (1-based), for tests.
func (s *Screen) AttrAt(row, col int) Attr { return s.cells[row-1][col-1].a }

// Dump returns the whole screen as text.
func (s *Screen) Dump() string {
	var b strings.Builder
	for r := 1; r <= Rows; r++ {
		b.WriteString(s.Text(r))
		b.WriteByte('\n')
	}
	return b.String()
}

// MoveCursor sets where the cursor rests after Flush.
func (s *Screen) MoveCursor(row, col int) { s.curRow, s.curCol = row, col; s.hideCursor = false }

// HideCursor hides the cursor until the next MoveCursor.
func (s *Screen) HideCursor() { s.hideCursor = true }

func sgr(a Attr, t Theme) string {
	fg, bg := a.FG, a.BG
	if fg < 0 {
		fg = t.Normal.FG
	}
	if bg < 0 {
		bg = t.Normal.BG
	}
	codes := []string{"0"}
	if a.Bold {
		codes = append(codes, "1")
	}
	if a.Underline {
		codes = append(codes, "4")
	}
	if a.Blink {
		codes = append(codes, "5")
	}
	if a.Reverse {
		codes = append(codes, "7")
	}
	codes = append(codes, fmt.Sprintf("38;5;%d", fg), fmt.Sprintf("48;5;%d", bg))
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

// Flush redraws the whole screen. 80x24 is small enough that a full redraw
// on every change is simpler and more robust than diffing.
func (s *Screen) Flush() error {
	var b strings.Builder
	b.WriteString("\x1b[?25l\x1b[H")
	for r := 0; r < Rows; r++ {
		fmt.Fprintf(&b, "\x1b[%d;1H", r+1)
		var last *Attr
		for c := 0; c < Cols; c++ {
			a := s.cells[r][c].a
			if last == nil || *last != a {
				b.WriteString(sgr(a, s.theme))
				aa := a
				last = &aa
			}
			b.WriteRune(s.cells[r][c].ch)
		}
	}
	b.WriteString(sgr(s.theme.Normal, s.theme))
	fmt.Fprintf(&b, "\x1b[%d;%dH", s.curRow, s.curCol)
	if !s.hideCursor {
		b.WriteString("\x1b[?25h")
	}
	_, err := io.WriteString(s.w, b.String())
	return err
}

// Reset puts the terminal back to normal when a session ends.
func (s *Screen) Reset() {
	io.WriteString(s.w, "\x1b[0m\x1b[2J\x1b[H\x1b[?25h")
}
