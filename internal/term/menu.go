package term

import (
	"fmt"
	"strconv"
	"strings"
)

// MenuItem is one numbered menu line. Items with an empty Code are group
// headings (like "CUSTOMER SERVICE" over its options on the 2018 menus).
type MenuItem struct {
	Num  int    // selection number shown
	Text string // option text
	Code string // what Run returns; "" = heading
}

// Menu is a grouped numbered menu in the Churchill Steel style: headings in
// yellow, numbered options under them, "ENTER SELECTION NUMBER" at the bottom.
type Menu struct {
	UI    *UI
	Title string
	Keys  string
	Items []MenuItem
	Note  string // optional line above the prompt
}

// Run shows the menu and returns the chosen item's Code, or "" on F3/X.
func (m *Menu) Run() (string, error) {
	u := m.UI
	for {
		m.draw()
		v, k, err := u.Prompt("ENTER SELECTION NUMBER:", 4, KindUpper)
		if err != nil {
			return "", err
		}
		u.ClearMessage()
		if k.Is(KeyF3) || v == "X" {
			return "", nil
		}
		if k.Is(KeyF1) || v == "?" {
			u.Message("H01I", "TYPE THE NUMBER BESIDE AN OPTION AND PRESS ENTER. F3 OR X GOES BACK")
			continue
		}
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err == nil {
			for _, it := range m.Items {
				if it.Code != "" && it.Num == n {
					return it.Code, nil
				}
			}
		}
		u.Message("F03E", "INVALID SELECTION")
	}
}

func (m *Menu) draw() {
	u := m.UI
	t := u.S.Theme()
	u.Begin(m.Title, m.Keys)
	// Lay the items out in up to two columns of body rows.
	rows := RowBodyEnd - RowBodyTop // leave row 20 free
	col, row := 3, RowBodyTop+1
	for i, it := range m.Items {
		if row > RowBodyTop+rows-1 {
			col, row = 42, RowBodyTop+1
		}
		if it.Code == "" {
			// keep a heading with at least one item below it
			if row >= RowBodyTop+rows-2 && col == 3 && i < len(m.Items)-1 {
				col, row = 42, RowBodyTop+1
			}
			if row > RowBodyTop+1 {
				row++ // blank line before a heading
			}
			u.S.Put(row, col, strings.ToUpper(it.Text), t.Title)
		} else {
			u.S.Put(row, col+1, fmt.Sprintf("%3d", it.Num), t.Label)
			u.S.Put(row, col+6, strings.ToUpper(it.Text), t.Title)
		}
		row++
	}
	if m.Note != "" {
		u.S.Put(RowBodyEnd, 3, strings.ToUpper(m.Note), t.Label)
	}
}
