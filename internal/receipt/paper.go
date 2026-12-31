package receipt

import (
	_ "embed"
	"fmt"
	"io"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Paper layout: every SCIS printout is plain ASCII text, 80 columns by 60
// lines, IBM Plex Mono 11 pt at 6 lines per inch, black only, so it prints the
// same on a monochrome laser on the sales floor as on a color printer in
// the back office (owner, 2026-12-31). The one non-text mark is a black
// Code 39 barcode on signature forms so a scanned copy files itself.
const (
	PageCols  = 80
	PageLines = 60
)

// IBM Plex Mono (SIL Open Font License 1.1, fonts/OFL-IBM-Plex.txt) is
// embedded so every printer and PDF viewer shows the same face. Its
// characters are 600/1000 em wide, the same as Courier, so 80 columns fit.
//
//go:embed fonts/IBMPlexMono-Regular.ttf
var plexMono []byte

//go:embed fonts/IBMPlexMono-Bold.ttf
var plexMonoBold []byte

// boldMark at the start of a body line prints that line in bold. It is
// stripped before printing, so the text itself stays plain ASCII.
const boldMark = "\x01"

// bigMark prints a line at double size (bold, 22 pt) across that line and
// the blank line after it. Used only for the document title.
const bigMark = "\x02"

// titleBand is the document title under the letterhead, printed double
// size and bold between two bold rules, so a receipt, an invoice and each
// form can be told apart at a glance. Still plain ASCII text:
//
//	################################################################################
//	                         SERVICE AUTHORIZATION          (double size)
//
//	################################################################################
func titleBand(title string) []string {
	t := strings.ToUpper(title)
	if len(t) > PageCols/2-2 {
		t = t[:PageCols/2-2]
	}
	return []string{boldMark + rule('#'), bigMark + center(t), "", boldMark + rule('#'), ""}
}

const fontName = "IBMPlexMono"

// Page is one sheet of text lines. Barcode, if set, prints as bars above
// the line BarcodeLine (0-based) with its human-readable text on that line.
type Page struct {
	Lines       []string
	Bold        []bool // per line; nil = all regular
	Big         []bool // per line: double size over this line and the next
	Barcode     string
	BarcodeLine int
}

// ASCII folds text to printable 7-bit ASCII: common accented letters lose
// their accents, curly quotes and dashes become plain ones, anything else
// becomes '?'. Tabs become spaces; other control characters are dropped.
func ASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case r >= 0x20 && r < 0x7f:
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			// drop control characters
		default:
			if f, ok := fold[r]; ok {
				b.WriteString(f)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

var fold = func() map[rune]string {
	m := map[rune]string{
		'\u2018': "'", '\u2019': "'", '\u201c': `"`, '\u201d': `"`, '\u2013': "-", '\u2014': "-",
		'\u2026': "...", '\u00a0': " ", '\u00b7': "-", '\u00d7': "x", '\u00df': "ss", '\u00c6': "AE", '\u00e6': "ae",
	}
	groups := map[string]string{
		"A": "ÀÁÂÃÄÅ", "a": "àáâãäå", "C": "Ç", "c": "ç", "E": "ÈÉÊË", "e": "èéêë", "I": "ÌÍÎÏ", "i": "ìíîï",
		"N": "Ñ", "n": "ñ", "O": "ÒÓÔÕÖØ", "o": "òóôõöø", "U": "ÙÚÛÜ", "u": "ùúûü", "Y": "Ý", "y": "ýÿ",
	}
	for to, from := range groups {
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()

// fit makes a line exactly safe: ASCII, no longer than PageCols.
func fit(s string) string {
	s = ASCII(s)
	if len(s) > PageCols {
		s = s[:PageCols]
	}
	return s
}

// pad returns s left-aligned in w columns (cut if longer).
func pad(s string, w int) string {
	if len(s) > w {
		return s[:w]
	}
	return s + strings.Repeat(" ", w-len(s))
}

// lr puts left and right text on one 80-column line.
func lr(left, right string) string {
	gap := PageCols - len(left) - len(right)
	if gap < 1 {
		left = pad(left, PageCols-len(right)-1)
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func center(s string) string {
	if len(s) >= PageCols {
		return s
	}
	return strings.Repeat(" ", (PageCols-len(s))/2) + s
}

func rule(ch byte) string { return strings.Repeat(string(ch), PageCols) }

// wrap breaks text into lines of at most w columns on spaces.
func wrap(s string, w int) []string {
	words := strings.Fields(s)
	var out []string
	line := ""
	for _, wd := range words {
		for len(wd) > w { // very long word: hard split
			if line != "" {
				out = append(out, line)
				line = ""
			}
			out = append(out, wd[:w])
			wd = wd[w:]
		}
		switch {
		case line == "":
			line = wd
		case len(line)+1+len(wd) <= w:
			line += " " + wd
		default:
			out = append(out, line)
			line = wd
		}
	}
	if line != "" || len(out) == 0 {
		out = append(out, line)
	}
	return out
}

// paginate splits body lines into pages with a footer on line 60.
func paginate(lines []string, footer func(page, of int) string) []Page {
	const body = PageLines - 2 // a blank line and the footer
	bold := make([]bool, len(lines))
	big := make([]bool, len(lines))
	for i := range lines {
		if strings.HasPrefix(lines[i], boldMark) {
			bold[i], lines[i] = true, lines[i][len(boldMark):]
		}
		if strings.HasPrefix(lines[i], bigMark) {
			big[i], lines[i] = true, lines[i][len(bigMark):]
		}
		lines[i] = fit(lines[i])
	}
	var pages []Page
	for len(lines) > 0 || len(pages) == 0 {
		n := len(lines)
		if n > body {
			n = body
		}
		pages = append(pages, Page{Lines: append([]string(nil), lines[:n]...), Bold: append([]bool(nil), bold[:n]...),
			Big: append([]bool(nil), big[:n]...)})
		lines, bold, big = lines[n:], bold[n:], big[n:]
	}
	for i := range pages {
		for len(pages[i].Lines) < PageLines-1 {
			pages[i].Lines = append(pages[i].Lines, "")
			pages[i].Bold = append(pages[i].Bold, false)
		}
		pages[i].Bold = append(pages[i].Bold, false)
		pages[i].Lines = append(pages[i].Lines, center(footer(i+1, len(pages))))
	}
	return pages
}

// WritePDF prints text pages: black IBM Plex Mono, nothing else but barcodes.
func WritePDF(w io.Writer, pages []Page) error {
	const (
		pt      = 11.0
		lineH   = 12.0 // 6 lines per inch
		charW   = pt * 0.6
		pageW   = 612.0
		topY    = 36.0
		leftX   = (pageW - PageCols*charW) / 2
		barH    = 30.0
		barUnit = 1.2
	)
	pdf := fpdf.New("P", "pt", "Letter", "")
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(0, 0, 0)
	pdf.SetCompression(true)
	pdf.AddUTF8FontFromBytes(fontName, "", plexMono)
	pdf.AddUTF8FontFromBytes(fontName, "B", plexMonoBold)
	if err := pdf.Error(); err != nil {
		return err
	}
	for _, p := range pages {
		pdf.AddPage()
		for i, l := range p.Lines {
			l = fit(l)
			if l == "" {
				continue
			}
			if i < len(p.Big) && p.Big[i] {
				t := strings.TrimSpace(l)
				pdf.SetFont(fontName, "B", 2*pt)
				x := leftX + (PageCols*charW-float64(len(t))*2*charW)/2
				pdf.Text(x, topY+float64(i+2)*lineH-4, t)
				continue
			}
			style := ""
			if i < len(p.Bold) && p.Bold[i] {
				style = "B"
			}
			pdf.SetFont(fontName, style, pt)
			pdf.Text(leftX, topY+float64(i+1)*lineH-2, l)
		}
		if p.Barcode != "" {
			y := topY + float64(p.BarcodeLine)*lineH - barH - 2
			width := code39Width(p.Barcode) * barUnit
			x := leftX + PageCols*charW - width
			if err := drawCode39(pdf, x, y, barH, barUnit, p.Barcode); err != nil {
				return err
			}
		}
	}
	return pdf.Output(w)
}

// Code 39: each character is 9 elements (bar, space, bar, ...), 3 wide.
// Patterns as 9 digits, 1 = wide, 0 = narrow.
var code39 = map[rune]string{
	'0': "000110100", '1': "100100001", '2': "001100001", '3': "101100000", '4': "000110001",
	'5': "100110000", '6': "001110000", '7': "000100101", '8': "100100100", '9': "001100100",
	'A': "100001001", 'B': "001001001", 'C': "101001000", 'D': "000011001", 'E': "100011000",
	'F': "001011000", 'G': "000001101", 'H': "100001100", 'I': "001001100", 'J': "000011100",
	'K': "100000011", 'L': "001000011", 'M': "101000010", 'N': "000010011", 'O': "100010010",
	'P': "001010010", 'Q': "000000111", 'R': "100000110", 'S': "001000110", 'T': "000010110",
	'U': "110000001", 'V': "011000001", 'W': "111000000", 'X': "010010001", 'Y': "110010000",
	'Z': "011010000", '-': "010000101", '.': "110000100", ' ': "011000100", '*': "010010100",
	'$': "010101000", '/': "010100010", '+': "010001010", '%': "000101010",
}

const wideRatio = 2.5

func code39Width(s string) float64 {
	n := float64(len(s) + 2) // plus start/stop '*'
	// each char: 6 narrow + 3 wide, plus one narrow gap between chars
	return n*(6+3*wideRatio) + (n - 1)
}

func drawCode39(pdf *fpdf.Fpdf, x, y, h, unit float64, s string) error {
	full := "*" + strings.ToUpper(s) + "*"
	for i, ch := range full {
		pat, ok := code39[ch]
		if !ok || (ch == '*' && i != 0 && i != len(full)-1) {
			return fmt.Errorf("barcode: %q can't be encoded in Code 39", ch)
		}
		for j, e := range pat {
			w := unit
			if e == '1' {
				w = unit * wideRatio
			}
			if j%2 == 0 { // bars on even positions
				pdf.Rect(x, y, w, h, "F")
			}
			x += w
		}
		x += unit // inter-character gap
	}
	return nil
}
