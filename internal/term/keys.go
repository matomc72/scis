package term

import (
	"errors"
	"io"
	"time"
)

// KeyCode identifies a non-printing key.
type KeyCode int

const (
	KeyRune KeyCode = iota // a printable character, in Key.Rune
	KeyEnter
	KeyBackspace
	KeyTab
	KeyEsc
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyDelete
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeyCtrlC
	KeyTimeout // no key within the idle timeout
)

type Key struct {
	Code KeyCode
	Rune rune
}

func (k Key) Is(c KeyCode) bool { return k.Code == c }

// ErrClosed means the terminal went away.
var ErrClosed = errors.New("terminal closed")

// ErrIdle means no key arrived within Keyboard.Idle (the 10-minute lock).
var ErrIdle = errors.New("idle timeout")

// Keyboard decodes VT100/xterm key sequences (what AccuTerm, PuTTY and
// Windows Terminal send) from a byte stream.
type Keyboard struct {
	bytes   chan byte
	done    chan struct{}
	err     error
	pending []byte
	// Idle is how long ReadKey waits before returning KeyTimeout (0 = forever).
	Idle time.Duration
}

func NewKeyboard(r io.Reader) *Keyboard {
	k := &Keyboard{bytes: make(chan byte, 256), done: make(chan struct{})}
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := r.Read(buf)
			for i := 0; i < n; i++ {
				k.bytes <- buf[i]
			}
			if err != nil {
				k.err = err
				close(k.done)
				return
			}
		}
	}()
	return k
}

const escWait = 60 * time.Millisecond

func (k *Keyboard) next(wait time.Duration) (byte, bool, error) {
	if len(k.pending) > 0 {
		b := k.pending[0]
		k.pending = k.pending[1:]
		return b, true, nil
	}
	var timer <-chan time.Time
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		timer = t.C
	}
	select {
	case b := <-k.bytes:
		return b, true, nil
	case <-timer:
		return 0, false, nil
	case <-k.done:
		// drain anything still buffered first
		select {
		case b := <-k.bytes:
			return b, true, nil
		default:
		}
		return 0, false, ErrClosed
	}
}

// ReadKey blocks for the next key.
func (k *Keyboard) ReadKey() (Key, error) {
	for {
		b, ok, err := k.next(k.Idle)
		if err != nil {
			return Key{}, err
		}
		if !ok {
			return Key{Code: KeyTimeout}, ErrIdle
		}
		switch {
		case b == '\r':
			// swallow a following \n (CRLF terminals)
			if nb, ok, _ := k.next(5 * time.Millisecond); ok && nb != '\n' {
				k.unread(nb)
			}
			return Key{Code: KeyEnter}, nil
		case b == '\n':
			return Key{Code: KeyEnter}, nil
		case b == 0x7f || b == 0x08:
			return Key{Code: KeyBackspace}, nil
		case b == '\t':
			return Key{Code: KeyTab}, nil
		case b == 0x03:
			return Key{Code: KeyCtrlC}, nil
		case b == 0x1b:
			return k.escape()
		case b < 0x20:
			continue // ignore other control characters
		case b < 0x80:
			return Key{Code: KeyRune, Rune: rune(b)}, nil
		default:
			// UTF-8 lead byte: collect the rest
			r := k.utf8(b)
			if r != 0 {
				return Key{Code: KeyRune, Rune: r}, nil
			}
		}
	}
}

// unread pushes a byte back so the next read returns it.
func (k *Keyboard) unread(b byte) {
	k.pending = append([]byte{b}, k.pending...)
}

func (k *Keyboard) utf8(lead byte) rune {
	need := 0
	switch {
	case lead&0xE0 == 0xC0:
		need = 1
	case lead&0xF0 == 0xE0:
		need = 2
	case lead&0xF8 == 0xF0:
		need = 3
	default:
		return 0
	}
	buf := []byte{lead}
	for i := 0; i < need; i++ {
		b, ok, _ := k.next(escWait)
		if !ok {
			return 0
		}
		buf = append(buf, b)
	}
	r := []rune(string(buf))
	if len(r) == 1 {
		return r[0]
	}
	return 0
}

var ss3 = map[byte]KeyCode{'A': KeyUp, 'B': KeyDown, 'C': KeyRight, 'D': KeyLeft,
	'H': KeyHome, 'F': KeyEnd, 'P': KeyF1, 'Q': KeyF2, 'R': KeyF3, 'S': KeyF4}

var tilde = map[string]KeyCode{"1": KeyHome, "2": KeyF12 /*unused*/, "3": KeyDelete, "4": KeyEnd,
	"7": KeyHome, "8": KeyEnd,
	"11": KeyF1, "12": KeyF2, "13": KeyF3, "14": KeyF4, "15": KeyF5, "17": KeyF6,
	"18": KeyF7, "19": KeyF8, "20": KeyF9, "21": KeyF10, "23": KeyF11, "24": KeyF12}

func (k *Keyboard) escape() (Key, error) {
	b, ok, err := k.next(escWait)
	if err != nil || !ok {
		return Key{Code: KeyEsc}, nil
	}
	switch b {
	case 'O': // SS3: ESC O P = F1, ESC O A = up
		c, ok, _ := k.next(escWait)
		if !ok {
			return Key{Code: KeyEsc}, nil
		}
		if code, found := ss3[c]; found {
			return Key{Code: code}, nil
		}
		return Key{Code: KeyEsc}, nil
	case '[': // CSI
		var params []byte
		for {
			c, ok, _ := k.next(escWait)
			if !ok {
				return Key{Code: KeyEsc}, nil
			}
			if c >= 0x40 && c <= 0x7e { // final byte
				switch c {
				case 'A', 'B', 'C', 'D', 'H', 'F':
					return Key{Code: ss3[c]}, nil
				case 'P', 'Q', 'R', 'S': // some terminals send CSI 1;mods P
					return Key{Code: ss3[c]}, nil
				case '~':
					p := string(params)
					if i := indexByte(p, ';'); i >= 0 {
						p = p[:i] // drop modifiers
					}
					if code, found := tilde[p]; found && p != "2" {
						return Key{Code: code}, nil
					}
					return Key{Code: KeyEsc}, nil
				default:
					return Key{Code: KeyEsc}, nil
				}
			}
			params = append(params, c)
			if len(params) > 16 {
				return Key{Code: KeyEsc}, nil
			}
		}
	default:
		k.unread(b)
		return Key{Code: KeyEsc}, nil
	}
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}
