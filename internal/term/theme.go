package term

import "strings"

// Theme holds the color roles from the spec's Colors table. The environment
// sets the background; the text roles stay the same on top of it.
type Theme struct {
	Env       string
	Normal    Attr // body text on the environment background
	Title     Attr // titles and menu text (yellow)
	Label     Attr // field labels and line numbers (white)
	Input     Attr // the field being typed in (reverse video)
	Required  Attr // required field not yet filled (yellow underline)
	Value     Attr // a filled field that isn't being edited
	Error     Attr // codes ending E: white on bright red
	Warning   Attr // codes ending W: black on yellow
	Info      Attr // codes ending I: bright green
	Flag      Attr // money owed / account flags: blinking red
	Keys      Attr // function key line: reverse video
	Box       Attr // drop-down boxes
	BoxSelect Attr // highlighted drop-down entry
}

// Environment backgrounds (xterm-256). PROD is navy blue, the organization's
// color (decided 2026-12-30).
var envBG = map[string]int{
	"PROD":     17,  // navy blue
	"TRAINING": 54,  // purple
	"TEST":     22,  // dark green
	"DEVT":     236, // dark gray
	"EXPR":     23,  // dark teal
}

// ThemeFor returns the theme for an environment name (PROD, TRAINING, TEST,
// DEVT, EXPR). Unknown names fall back to DEVT so nothing unknown looks like PROD.
func ThemeFor(env string) Theme {
	env = strings.ToUpper(env)
	bg, ok := envBG[env]
	if !ok {
		env, bg = "DEVT", envBG["DEVT"]
	}
	const (
		white  = 15
		yellow = 226
		black  = 16
		red    = 196
		green  = 46
	)
	return Theme{
		Env:       env,
		Normal:    Attr{FG: white, BG: bg},
		Title:     Attr{FG: yellow, BG: bg, Bold: true},
		Label:     Attr{FG: white, BG: bg},
		Input:     Attr{FG: white, BG: bg, Reverse: true},
		Required:  Attr{FG: yellow, BG: bg, Underline: true},
		Value:     Attr{FG: yellow, BG: bg},
		Error:     Attr{FG: white, BG: red, Bold: true},
		Warning:   Attr{FG: black, BG: yellow},
		Info:      Attr{FG: green, BG: bg, Bold: true},
		Flag:      Attr{FG: red, BG: bg, Bold: true, Blink: true},
		Keys:      Attr{FG: white, BG: bg, Reverse: true},
		Box:       Attr{FG: yellow, BG: black},
		BoxSelect: Attr{FG: black, BG: yellow},
	}
}
