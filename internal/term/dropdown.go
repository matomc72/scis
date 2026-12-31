package term

import (
	"fmt"
	"strconv"
	"strings"
)

// DropDown shows a pop-up list beside a field. Arrows or a number move the
// highlight, Enter picks it, F3/Esc leaves without changing. Typing a letter
// jumps to the first code starting with it. Returns the chosen code.
func (u *UI) DropDown(row, col int, title string, choices []Choice, current string) (string, Key, error) {
	t := u.S.Theme()
	if len(choices) == 0 {
		return "", Key{Code: KeyEsc}, nil
	}
	sel := 0
	for i, c := range choices {
		if c.Code == current {
			sel = i
		}
	}
	// Box size
	w := len(title) + 4
	for i, c := range choices {
		n := len(choiceLine(i, c)) + 4
		if n > w {
			w = n
		}
	}
	maxRows := RowBodyEnd - RowBodyTop - 1 // inside lines available
	visible := len(choices)
	if visible > maxRows {
		visible = maxRows
	}
	h := visible + 2
	top := row + 1
	if top+h-1 > RowBodyEnd {
		top = RowBodyEnd - h + 1
	}
	if top < RowBodyTop {
		top = RowBodyTop
	}
	left := col
	if left+w-1 > Cols {
		left = Cols - w + 1
	}
	// Save what the box covers.
	saved := u.saveRect(top, left, h, w)
	defer u.restoreRect(top, left, saved)

	scroll := 0
	numBuf := ""
	for {
		if sel < scroll {
			scroll = sel
		}
		if sel >= scroll+visible {
			scroll = sel - visible + 1
		}
		// border
		u.S.Put(top, left, "+"+padCenter(" "+strings.ToUpper(title)+" ", w-2, '-')+"+", t.Box)
		for i := 0; i < visible; i++ {
			idx := scroll + i
			line := " " + choiceLine(idx, choices[idx])
			line += strings.Repeat(" ", w-2-len(line))
			a := t.Box
			if idx == sel {
				a = t.BoxSelect
			}
			u.S.Put(top+1+i, left, "|", t.Box)
			u.S.Put(top+1+i, left+1, line, a)
			u.S.Put(top+1+i, left+w-1, "|", t.Box)
		}
		more := strings.Repeat("-", w-2)
		if scroll+visible < len(choices) {
			more = padCenter(" MORE ", w-2, '-')
		}
		u.S.Put(top+h-1, left, "+"+more+"+", t.Box)
		u.S.HideCursor()
		u.S.ClearRows(RowPrompt, RowPrompt)
		u.S.Put(RowPrompt, 1, "ARROWS OR NUMBER TO MOVE, ENTER TO PICK, F3 TO CANCEL", t.Title)
		if err := u.S.Flush(); err != nil {
			return "", Key{}, err
		}
		k, err := u.K.ReadKey()
		if err != nil {
			return "", k, err
		}
		switch k.Code {
		case KeyUp:
			if sel > 0 {
				sel--
			}
			numBuf = ""
		case KeyDown:
			if sel < len(choices)-1 {
				sel++
			}
			numBuf = ""
		case KeyHome:
			sel = 0
		case KeyEnd:
			sel = len(choices) - 1
		case KeyEnter, KeyF12, KeyTab:
			u.S.ClearRows(RowPrompt, RowPrompt)
			return choices[sel].Code, Key{Code: KeyEnter}, nil
		case KeyF3, KeyEsc, KeyF4:
			u.S.ClearRows(RowPrompt, RowPrompt)
			if k.Code == KeyF4 {
				k = Key{Code: KeyEsc}
			}
			return current, k, nil
		case KeyRune:
			r := k.Rune
			if r >= '0' && r <= '9' {
				numBuf += string(r)
				n, _ := strconv.Atoi(numBuf)
				if n >= 1 && n <= len(choices) {
					sel = n - 1
				} else {
					numBuf = string(r)
					n, _ = strconv.Atoi(numBuf)
					if n >= 1 && n <= len(choices) {
						sel = n - 1
					}
				}
				if len(numBuf) >= len(strconv.Itoa(len(choices))) {
					numBuf = ""
				}
				continue
			}
			up := strings.ToUpper(string(r))
			for i := 1; i <= len(choices); i++ {
				j := (sel + i) % len(choices)
				if strings.HasPrefix(strings.ToUpper(choices[j].Code), up) {
					sel = j
					break
				}
			}
		}
	}
}

func choiceLine(i int, c Choice) string {
	s := fmt.Sprintf("%2d %s", i+1, c.Code)
	if c.Text != "" && c.Text != c.Code {
		s += "  " + c.Text
	}
	return s
}

func padCenter(s string, w int, fill rune) string {
	if len(s) >= w {
		return s[:w]
	}
	l := (w - len(s)) / 2
	r := w - len(s) - l
	return strings.Repeat(string(fill), l) + s + strings.Repeat(string(fill), r)
}

func (u *UI) saveRect(top, left, h, w int) [][]cell {
	out := make([][]cell, h)
	for r := 0; r < h; r++ {
		out[r] = make([]cell, w)
		for c := 0; c < w; c++ {
			rr, cc := top+r-1, left+c-1
			if rr >= 0 && rr < Rows && cc >= 0 && cc < Cols {
				out[r][c] = u.S.cells[rr][cc]
			}
		}
	}
	return out
}

func (u *UI) restoreRect(top, left int, saved [][]cell) {
	for r := range saved {
		for c := range saved[r] {
			rr, cc := top+r-1, left+c-1
			if rr >= 0 && rr < Rows && cc >= 0 && cc < Cols {
				u.S.cells[rr][cc] = saved[r][c]
			}
		}
	}
}
