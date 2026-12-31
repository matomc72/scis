package term

import (
	"fmt"
	"strings"
	"time"
)

// Frame is what lines 1 and 2 show on every screen.
type Frame struct {
	Company  string // e.g. STRATFORD TECHNOLOGY
	Location string // e.g. B100
	Terminal string // e.g. B100-REG01
	User     string // e.g. MATOMC (blank before logon)
	Operator string // line 2 center after logon: "Michael A. Tomc - matomc - 1756"
	Env      string // PROD, TRAINING, TEST, DEVT, EXPR
	Pinned   string // e.g. PINNED UNTIL 03/30/27 (optional)
}

// UI is one terminal session's screen plus keyboard.
type UI struct {
	S     *Screen
	K     *Keyboard
	F     Frame
	Now   func() time.Time
	title string
	keys  string
	// the line-22 message survives a redraw until it is cleared or replaced
	msgCode, msgText string
}

func NewUI(s *Screen, k *Keyboard, f Frame) *UI {
	return &UI{S: s, K: k, F: f, Now: time.Now}
}

// Begin starts a new screen: frame on lines 1-3 and 21, function keys on 24.
func (u *UI) Begin(screenName, keys string) {
	u.title, u.keys = screenName, keys
	t := u.S.Theme()
	u.S.Clear()
	now := u.Now()
	left := u.F.Company
	center := "S . C . I . S ."
	right := fmt.Sprintf("%-5s %s  %s", u.F.Location, now.Format("01/02/06"), now.Format("15:04"))
	u.S.Put(RowTitle, 1, left, t.Title)
	u.S.Put(RowTitle, (Cols-len(center))/2+1, center, t.Title)
	u.S.Put(RowTitle, Cols-len(right)+1, right, t.Title)
	// Line 2: screen name left, the signed-on person centered under
	// "S . C . I . S .", terminal and environment right.
	hdr := strings.TrimSpace(fmt.Sprintf("%s  %s", u.F.Terminal, t.Env))
	rightStart := Cols - len(hdr) + 1
	title := strings.ToUpper(screenName)
	if op := u.F.Operator; op != "" {
		l := len([]rune(op))
		start := (Cols-l)/2 + 1
		if start < len(title)+3 {
			start = len(title) + 3
		}
		if start+l > rightStart-1 {
			start = rightStart - 1 - l
		}
		if start < 1 {
			start = 1
		}
		if len(title) > start-2 {
			title = title[:max(start-2, 0)]
		}
		u.S.Put(RowHeader, start, op, t.Label)
	}
	u.S.Put(RowHeader, 1, title, t.Title)
	u.S.Put(RowHeader, rightStart, hdr, t.Label)
	if u.F.Pinned != "" {
		u.S.Put(RowHeader, 30, u.F.Pinned, t.Warning)
	}
	u.S.Fill(RowRuleTop, 1, Cols, '-', t.Normal)
	u.S.Fill(RowRuleBot, 1, Cols, '-', t.Normal)
	u.drawKeys()
	u.drawMessage(false)
}

func (u *UI) drawKeys() {
	t := u.S.Theme()
	u.S.ClearRows(RowKeys, RowKeys)
	k := u.keys
	if len(k) < Cols {
		k += strings.Repeat(" ", Cols-len(k))
	}
	u.S.Put(RowKeys, 1, k, t.Keys)
}

// Message shows a coded message on line 22. The code's last letters choose
// the color: E error, W warning, anything else information.
func (u *UI) Message(code, text string) {
	u.msgCode, u.msgText = code, text
	u.drawMessage(true)
}

func (u *UI) drawMessage(beep bool) {
	code, text := u.msgCode, u.msgText
	t := u.S.Theme()
	u.S.ClearRows(RowMessage, RowMessage)
	if code == "" && text == "" {
		return
	}
	a := t.Info
	switch {
	case strings.HasSuffix(code, "E") || strings.HasSuffix(code, "LO"):
		a = t.Error
	case strings.HasSuffix(code, "W"):
		a = t.Warning
	}
	line := strings.TrimSpace(fmt.Sprintf("%-6s %s", code, strings.ToUpper(text)))
	if len(line) < Cols {
		line += strings.Repeat(" ", Cols-len(line))
	}
	u.S.Put(RowMessage, 1, line, a)
	if a == t.Error && beep {
		u.S.w.Write([]byte("\a"))
	}
}

// ClearMessage blanks line 22.
func (u *UI) ClearMessage() { u.Message("", "") }

// Err is a coded message returned by field checks.
type Err struct{ Code, Text string }

func (e *Err) Error() string { return e.Code + " " + e.Text }

// E builds an Err.
func E(code, text string) *Err { return &Err{code, text} }

// ReadLine edits a value at row/col, width characters wide. It returns on
// Enter, Esc, Tab, arrows or any function key, with the key that ended it.
func (u *UI) ReadLine(row, col, width int, initial string, kind FieldKind) (string, Key, error) {
	t := u.S.Theme()
	val := []rune(initial)
	// Typing over an existing value replaces it (Backspace edits it instead),
	// and Enter keeps it: the CHANGE WHICH LINE habit.
	fresh := initial != ""
	for {
		shown := string(val)
		if kind == KindPassword {
			shown = strings.Repeat("*", len(val))
		}
		pad := width - len([]rune(shown))
		if pad < 0 {
			shown = string([]rune(shown)[len([]rune(shown))-width:])
			pad = 0
		}
		u.S.Put(row, col, shown+strings.Repeat("_", pad), t.Input)
		cur := col + len([]rune(shown))
		if cur > col+width-1 {
			cur = col + width - 1
		}
		u.S.MoveCursor(row, cur)
		if err := u.S.Flush(); err != nil {
			return "", Key{}, err
		}
		k, err := u.K.ReadKey()
		if err != nil {
			return "", k, err
		}
		switch k.Code {
		case KeyRune:
			r := k.Rune
			if kind.uppercase() {
				r = []rune(strings.ToUpper(string(r)))[0]
			}
			if !kind.accepts(r) {
				continue
			}
			if fresh {
				val, fresh = nil, false
			}
			if len(val) < width {
				val = append(val, r)
			}
		case KeyBackspace:
			fresh = false
			if len(val) > 0 {
				val = val[:len(val)-1]
			}
		default:
			return string(val), k, nil
		}
	}
}

// Prompt shows a prompt on line 23 and reads an answer after it.
func (u *UI) Prompt(text string, width int, kind FieldKind) (string, Key, error) {
	t := u.S.Theme()
	u.S.ClearRows(RowPrompt, RowPrompt)
	text = strings.ToUpper(text)
	u.S.Put(RowPrompt, 1, text, t.Title)
	v, k, err := u.ReadLine(RowPrompt, len(text)+2, width, "", kind)
	u.S.ClearRows(RowPrompt, RowPrompt)
	return v, k, err
}

// Confirm asks a Y/N question on line 23.
func (u *UI) Confirm(text string) (bool, error) {
	for {
		v, k, err := u.Prompt(text+" (Y/N):", 1, KindUpper)
		if err != nil {
			return false, err
		}
		if k.Is(KeyF3) || k.Is(KeyEsc) {
			return false, nil
		}
		switch v {
		case "Y":
			return true, nil
		case "N":
			return false, nil
		}
	}
}

// Pause shows a message and waits for Enter (or any function key).
func (u *UI) Pause(text string) (Key, error) {
	t := u.S.Theme()
	u.S.ClearRows(RowPrompt, RowPrompt)
	u.S.Put(RowPrompt, 1, strings.ToUpper(text), t.Title)
	u.S.MoveCursor(RowPrompt, len(text)+2)
	if err := u.S.Flush(); err != nil {
		return Key{}, err
	}
	for {
		k, err := u.K.ReadKey()
		if err != nil {
			return k, err
		}
		if k.Code != KeyRune {
			u.S.ClearRows(RowPrompt, RowPrompt)
			return k, nil
		}
	}
}
