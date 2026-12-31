package term

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

// newTestUI builds a UI that reads the given keystrokes.
func newTestUI(t *testing.T, keys string) (*UI, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	s := NewScreen(&out, ThemeFor("DEVT"))
	k := NewKeyboard(&slowReader{data: []byte(keys)})
	u := NewUI(s, k, Frame{Company: "STRATFORD TECHNOLOGY", Location: "B999", Terminal: "B999-REG01", User: "TEST", Env: "DEVT"})
	u.Now = func() time.Time { return time.Date(2026, 12, 31, 9, 5, 0, 0, time.UTC) }
	return u, &out
}

// slowReader hands out one key at a time so escape sequences arrive whole
// but separate keys don't run together.
type slowReader struct {
	data []byte
	pos  int
}

func (r *slowReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		time.Sleep(20 * time.Millisecond)
		return 0, io.EOF
	}
	n := 1
	if r.data[r.pos] == 0x1b { // send a whole escape sequence together
		n = 2
		for r.pos+n < len(r.data) && n < 6 {
			c := r.data[r.pos+n-1]
			if n > 2 && (c == '~' || (c >= 'A' && c <= 'Z' && n > 2)) {
				break
			}
			n++
		}
		if r.pos+n > len(r.data) {
			n = len(r.data) - r.pos
		}
	}
	copy(p, r.data[r.pos:r.pos+n])
	r.pos += n
	time.Sleep(time.Millisecond)
	return n, nil
}

const (
	f3  = "\x1bOR"
	f12 = "\x1b[24~"
	dn  = "\x1b[B"
)

func TestMoney(t *testing.T) {
	cases := map[string]int64{"12.5": 1250, "0.01": 1, "1234": 123400, ".5": 50, "$3.99": 399}
	for in, want := range cases {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseMoney("1.234"); err == nil {
		t.Error("expected error for 3 decimals")
	}
	if Money(123456) != "1,234.56" || Money(-2999) != "29.99-" || Money(5) != "0.05" {
		t.Errorf("Money formatting wrong: %s %s %s", Money(123456), Money(-2999), Money(5))
	}
}

func TestThemeProdIsNavy(t *testing.T) {
	if ThemeFor("PROD").Normal.BG != 17 {
		t.Fatal("PROD background must be navy (xterm 17)")
	}
	if ThemeFor("bogus").Env != "DEVT" {
		t.Fatal("unknown environments must fall back to DEVT, never PROD")
	}
}

func TestKeyboardDecodesFunctionKeys(t *testing.T) {
	k := NewKeyboard(&slowReader{data: []byte("\x1bOP\x1b[15~\x1b[24~A\r\n" + dn)})
	want := []KeyCode{KeyF1, KeyF5, KeyF12, KeyRune, KeyEnter, KeyDown}
	for i, w := range want {
		got, err := k.ReadKey()
		if err != nil || got.Code != w {
			t.Fatalf("key %d: got %v %v, want %v", i, got, err, w)
		}
	}
}

func TestFormFirstPassThenChangeWhichLine(t *testing.T) {
	// first pass: NAME, PHONE, TYPE (drop-down: Down then Enter = 2nd choice)
	// then CHANGE WHICH LINE: 1, new name, then Enter to accept
	keys := "smith\r" + "4405551234\r" + dn + "\r" + "1\r" + "jones\r" + "\r"
	u, _ := newTestUI(t, keys)
	f := &Form{UI: u, NewRecord: true, Title: "TEST FORM", Keys: "F1=HELP F3=EXIT F12=SAVE", Fields: []*Field{
		{Label: "NAME", Width: 20, Required: true},
		{Label: "PHONE", Width: 10, Kind: KindPhone},
		{Label: "TYPE", Kind: KindChoice, Required: true, Choices: []Choice{{"C", "CONSUMER"}, {"B", "BUSINESS"}}},
	}}
	res, _, err := f.Run()
	if err != nil || res != Accepted {
		t.Fatalf("Run = %v %v", res, err)
	}
	if f.Get("NAME") != "JONES" || f.Get("PHONE") != "4405551234" || f.Get("TYPE") != "B" {
		t.Fatalf("values: %q %q %q", f.Get("NAME"), f.Get("PHONE"), f.Get("TYPE"))
	}
	if !strings.Contains(u.S.Text(6), "440-555-1234") {
		t.Errorf("phone not formatted on screen: %q", u.S.Text(6))
	}
	if !strings.Contains(u.S.Text(7), "B BUSINESS") {
		t.Errorf("choice not shown with text: %q", u.S.Text(7))
	}
}

func TestFormRejectsBadLineAndRequired(t *testing.T) {
	keys := "\r" + "abc\r" + "9\r" + f3
	u, _ := newTestUI(t, keys)
	f := &Form{UI: u, NewRecord: true, Title: "T", Fields: []*Field{{Label: "NAME", Width: 10, Required: true}}}
	res, _, _ := f.Run()
	if res != Exited {
		t.Fatalf("want Exited, got %v", res)
	}
	if f.Get("NAME") != "ABC" {
		t.Fatalf("name %q", f.Get("NAME"))
	}
}

func TestHiddenFieldAppearsForLocal(t *testing.T) {
	// DOMAIN drop-down: press 5 (LOCAL) then Enter; SUB-SYSTEM appears: Enter picks first.
	keys := "5\r" + "\r" + "\r"
	u, _ := newTestUI(t, keys)
	f := &Form{UI: u, NewRecord: true, Title: "LOGON", Fields: []*Field{
		{Label: "LOGON DOMAIN", Kind: KindChoice, Required: true, Choices: []Choice{{"HOMEOFFICE", ""}, {"HUB", ""}, {"BRANCH", ""}, {"MOBILE", ""}, {"LOCAL", ""}}},
		{Label: "SUB-SYSTEM", Kind: KindChoice, Required: true, Choices: []Choice{{"TRAINING", ""}, {"FLDTEST", ""}},
			Hidden: func(f *Form) bool { return f.Get("LOGON DOMAIN") != "LOCAL" }},
	}}
	if res, _, err := f.Run(); err != nil || res != Accepted {
		t.Fatalf("Run = %v %v", res, err)
	}
	if f.Get("LOGON DOMAIN") != "LOCAL" || f.Get("SUB-SYSTEM") != "TRAINING" {
		t.Fatalf("got %q %q", f.Get("LOGON DOMAIN"), f.Get("SUB-SYSTEM"))
	}
}

func TestMenu(t *testing.T) {
	u, _ := newTestUI(t, "7\r2\r")
	m := &Menu{UI: u, Title: "MAIN MENU", Items: []MenuItem{
		{Text: "CUSTOMER SERVICE"}, {Num: 1, Text: "CUSTOMER ACCOUNTS", Code: "CUST"}, {Num: 2, Text: "WORK ORDERS", Code: "WO"},
	}}
	got, err := m.Run()
	if err != nil || got != "WO" {
		t.Fatalf("menu = %q %v", got, err)
	}
	if !strings.Contains(u.S.Text(RowTitle), "STRATFORD TECHNOLOGY") || !strings.Contains(u.S.Text(RowHeader), "B999-REG01") {
		t.Errorf("frame wrong:\n%s", u.S.Dump())
	}
}
