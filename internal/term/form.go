package term

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// FieldKind controls what a field accepts.
type FieldKind int

const (
	KindUpper    FieldKind = iota // letters/digits/punctuation, forced to upper case
	KindText                      // free text, case kept (notes)
	KindDigits                    // 0-9 only
	KindMoney                     // 0-9 and one decimal point
	KindPassword                  // masked, case kept
	KindDate                      // MM/DD/YY
	KindPhone                     // digits, shown ###-###-####
	KindChoice                    // drop-down only (Choices)
)

func (k FieldKind) uppercase() bool { return k == KindUpper || k == KindDate || k == KindChoice }

func (k FieldKind) accepts(r rune) bool {
	switch k {
	case KindDigits, KindPhone:
		return r >= '0' && r <= '9'
	case KindMoney:
		return (r >= '0' && r <= '9') || r == '.'
	case KindDate:
		return (r >= '0' && r <= '9') || r == '/'
	default:
		return unicode.IsPrint(r)
	}
}

// Choice is one drop-down entry: Code is stored, Text is shown beside it.
type Choice struct{ Code, Text string }

// Field is one numbered line on a form.
type Field struct {
	Label    string
	Width    int
	Kind     FieldKind
	Required bool
	ReadOnly bool
	Choices  []Choice            // for KindChoice (and F4 lookup on others)
	Check    func(v string) *Err // optional validation
	Help     string              // F1 text
	Value    string
	Hidden   func(f *Form) bool // e.g. SUB-SYSTEM only when DOMAIN = LOCAL
}

// Form is a screen of numbered fields with the CHANGE WHICH LINE loop.
type Form struct {
	UI     *UI
	Title  string
	Keys   string
	Fields []*Field
	LabelW int // label column width (default 18)
	Top    int // first body row (default 5)
	// Extra draws anything else on the screen (totals, flags) after the fields.
	Extra func(f *Form)
	// OnKey handles screen-specific keys (F7-F11) on the CHANGE WHICH LINE
	// prompt. Return done=true to leave the form with that key.
	OnKey func(f *Form, k Key) (done bool, err error)
	// Validate runs on F12/accept across all fields.
	Validate func(f *Form) *Err
	// NoChangeLine skips CHANGE WHICH LINE and returns after the first pass
	// (logon uses this).
	NoChangeLine bool
	// NewRecord walks down every field once before CHANGE WHICH LINE
	// (creating something); without it the form opens at CHANGE WHICH LINE.
	NewRecord bool
}

// Result is how a form ended.
type Result int

const (
	Accepted Result = iota // F12 / Enter on an empty CHANGE WHICH LINE
	Exited                 // F3 / X
	Custom                 // OnKey asked to leave
)

// Get returns a field's value by label.
func (f *Form) Get(label string) string {
	for _, fl := range f.Fields {
		if fl.Label == label {
			return fl.Value
		}
	}
	return ""
}

// Field returns a field by label.
func (f *Form) Field(label string) *Field {
	for _, fl := range f.Fields {
		if fl.Label == label {
			return fl
		}
	}
	return nil
}

func (f *Form) visible() []*Field {
	var out []*Field
	for _, fl := range f.Fields {
		if fl.Hidden != nil && fl.Hidden(f) {
			continue
		}
		out = append(out, fl)
	}
	return out
}

func (f *Form) labelW() int {
	if f.LabelW == 0 {
		return 18
	}
	return f.LabelW
}

func (f *Form) top() int {
	if f.Top == 0 {
		return 5
	}
	return f.Top
}

// layout returns the screen row of each visible field. Up to 15 fields go in
// one column; more spill into a second column at 41.
func (f *Form) pos(i int) (row, col int) {
	per := RowBodyEnd - f.top() + 1
	if i < per {
		return f.top() + i, 1
	}
	return f.top() + i - per, 41
}

func displayValue(fl *Field) string {
	v := fl.Value
	switch fl.Kind {
	case KindPassword:
		return strings.Repeat("*", len(v))
	case KindPhone:
		if len(v) == 10 {
			return v[0:3] + "-" + v[3:6] + "-" + v[6:]
		}
	case KindChoice:
		for _, c := range fl.Choices {
			if c.Code == v && c.Text != "" && c.Text != c.Code {
				return v + " " + c.Text
			}
		}
	}
	return v
}

func (f *Form) valueCol(col int) int { return col + 4 + f.labelW() }

// Draw paints the whole form.
func (f *Form) Draw() {
	u := f.UI
	t := u.S.Theme()
	u.Begin(f.Title, f.Keys)
	for i, fl := range f.visible() {
		row, col := f.pos(i)
		u.S.Put(row, col, fmt.Sprintf("%2d.", i+1), t.Label)
		u.S.Put(row, col+4, strings.ToUpper(fl.Label), t.Label)
		vc := f.valueCol(col)
		shown := displayValue(fl)
		width := fl.Width
		if fl.Kind == KindChoice {
			width = f.choiceWidth(fl)
		}
		switch {
		case shown == "" && fl.Required && !fl.ReadOnly:
			u.S.Put(row, vc, strings.Repeat(" ", fl.Width), t.Required)
		case fl.ReadOnly:
			u.S.Put(row, vc, shown, t.Label)
		default:
			if len(shown) > width {
				width = len(shown)
			}
			u.S.Put(row, vc, shown, t.Value)
		}
	}
	if f.Extra != nil {
		f.Extra(f)
	}
}

func (f *Form) choiceWidth(fl *Field) int {
	w := fl.Width
	for _, c := range fl.Choices {
		n := len(c.Code)
		if c.Text != "" && c.Text != c.Code {
			n += 1 + len(c.Text)
		}
		if n > w {
			w = n
		}
	}
	return w
}

// Run fills the form: a first pass down every field, then CHANGE WHICH LINE.
func (f *Form) Run() (Result, Key, error) {
	u := f.UI
	vis := f.visible()
	if f.NewRecord || f.NoChangeLine {
		for i := 0; i < len(f.visible()); {
			vis = f.visible()
			fl := vis[i]
			if fl.ReadOnly {
				i++
				continue
			}
			f.Draw()
			k, err := f.edit(i)
			if err != nil {
				return Exited, k, err
			}
			switch k.Code {
			case KeyF3:
				return Exited, k, nil
			case KeyF12:
				i = len(vis) // jump to the end of the pass
				continue
			case KeyUp:
				if i > 0 {
					i--
				}
				continue
			case KeyRune:
				if k.Rune == '^' && i > 0 {
					i--
					continue
				}
			}
			i++
		}
	}
	if f.NoChangeLine {
		f.Draw()
		if e := f.check(); e != nil {
			u.Message(e.Code, e.Text)
		}
		return Accepted, Key{Code: KeyEnter}, nil
	}
	for {
		f.Draw()
		v, k, err := u.Prompt("CHANGE WHICH LINE?", 3, KindUpper)
		if err != nil {
			return Exited, k, err
		}
		u.ClearMessage()
		if f.OnKey != nil && k.Code >= KeyF5 && k.Code <= KeyF11 {
			done, err := f.OnKey(f, k)
			if err != nil {
				return Exited, k, err
			}
			if done {
				return Custom, k, nil
			}
			continue
		}
		switch {
		case k.Is(KeyF3) || v == "X":
			return Exited, k, nil
		case k.Is(KeyF1) || v == "?":
			u.Message("H01I", "ENTER A LINE NUMBER TO CHANGE, ENTER OR F12 TO ACCEPT, F3 TO EXIT")
			continue
		case k.Is(KeyF12) || (k.Is(KeyEnter) && v == ""):
			if e := f.check(); e != nil {
				u.Message(e.Code, e.Text)
				continue
			}
			return Accepted, k, nil
		}
		n, convErr := strconv.Atoi(v)
		vis = f.visible()
		if convErr != nil || n < 1 || n > len(vis) {
			u.Message("F01E", "INVALID LINE NUMBER")
			continue
		}
		if vis[n-1].ReadOnly {
			u.Message("F02E", "THAT LINE CANNOT BE CHANGED HERE")
			continue
		}
		f.Draw()
		if _, err := f.edit(n - 1); err != nil {
			return Exited, Key{}, err
		}
	}
}

// check runs required, field and form checks.
func (f *Form) check() *Err {
	for _, fl := range f.visible() {
		if fl.Required && fl.Value == "" {
			return E("V01E", fl.Label+" IS REQUIRED")
		}
		if fl.Check != nil && fl.Value != "" {
			if e := fl.Check(fl.Value); e != nil {
				return e
			}
		}
	}
	if f.Validate != nil {
		return f.Validate(f)
	}
	return nil
}

// edit edits visible field i until it holds a valid value or the user leaves.
func (f *Form) edit(i int) (Key, error) {
	u := f.UI
	fl := f.visible()[i]
	row, col := f.pos(i)
	vc := f.valueCol(col)
	for {
		if fl.Kind == KindChoice {
			code, k, err := u.DropDown(row, vc, fl.Label, fl.Choices, fl.Value)
			if err != nil {
				return k, err
			}
			if k.Is(KeyF3) || k.Is(KeyEsc) {
				if k.Is(KeyEsc) {
					k = Key{Code: KeyEnter}
				}
				if fl.Required && fl.Value == "" && k.Is(KeyEnter) {
					u.Message("V01E", fl.Label+" IS REQUIRED")
					f.Draw()
					continue
				}
				return k, nil
			}
			if fl.Check != nil && code != "" {
				// a choice can change what other fields offer (PDAP issuer
				// -> certification list) or be refused
				if e := fl.Check(code); e != nil {
					u.Message(e.Code, e.Text)
					continue
				}
			}
			fl.Value = code
			u.ClearMessage()
			return k, nil
		}
		initial := fl.Value
		v, k, err := u.ReadLine(row, vc, fl.Width, initial, fl.Kind)
		if err != nil {
			return k, err
		}
		if k.Is(KeyF3) || k.Is(KeyUp) || (k.Is(KeyRune) && k.Rune == '^') {
			return k, nil
		}
		if k.Is(KeyF1) {
			help := fl.Help
			if help == "" {
				help = "ENTER " + fl.Label
			}
			u.Message("H01I", help)
			continue
		}
		if k.Is(KeyF4) && len(fl.Choices) > 0 {
			code, _, err := u.DropDown(row, vc, fl.Label, fl.Choices, fl.Value)
			if err != nil {
				return k, err
			}
			if code != "" {
				fl.Value = code
			}
			f.Draw()
			continue
		}
		v = strings.TrimSpace(v)
		if fl.Kind == KindMoney && v != "" {
			if _, err := ParseMoney(v); err != nil {
				u.Message("V02E", "INVALID AMOUNT")
				continue
			}
		}
		if fl.Kind == KindDate && v != "" {
			if !validDate(v) {
				u.Message("V03E", "DATE MUST BE MM/DD/YY")
				continue
			}
		}
		if fl.Kind == KindPhone && v != "" && len(v) != 10 {
			u.Message("V04E", "PHONE MUST BE 10 DIGITS")
			continue
		}
		if v == "" && fl.Required {
			u.Message("V01E", fl.Label+" IS REQUIRED")
			continue
		}
		if fl.Check != nil && v != "" {
			if e := fl.Check(v); e != nil {
				u.Message(e.Code, e.Text)
				continue
			}
		}
		fl.Value = v
		u.ClearMessage()
		return k, nil
	}
}

func validDate(v string) bool {
	if len(v) != 8 || v[2] != '/' || v[5] != '/' {
		return false
	}
	m, err1 := strconv.Atoi(v[0:2])
	d, err2 := strconv.Atoi(v[3:5])
	_, err3 := strconv.Atoi(v[6:8])
	return err1 == nil && err2 == nil && err3 == nil && m >= 1 && m <= 12 && d >= 1 && d <= 31
}

// ParseMoney turns "12.5" into 1250 cents.
func ParseMoney(v string) (int64, error) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "$"))
	if v == "" {
		return 0, fmt.Errorf("empty")
	}
	parts := strings.Split(v, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("bad amount")
	}
	whole, err := strconv.ParseInt(parts[0]+"0", 10, 64) // "" -> 0
	if err != nil {
		return 0, err
	}
	whole /= 10
	cents := int64(0)
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) > 2 {
			return 0, fmt.Errorf("too many decimals")
		}
		for len(frac) < 2 {
			frac += "0"
		}
		c, err := strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, err
		}
		cents = c
	}
	return whole*100 + cents, nil
}

// Money formats cents as 1,234.56 (negative with a trailing minus, like the
// 2018 receipts' credit lines).
func Money(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := strconv.FormatInt(c/100, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("%s.%02d", b.String(), c%100)
	if neg {
		out += "-"
	}
	return out
}
