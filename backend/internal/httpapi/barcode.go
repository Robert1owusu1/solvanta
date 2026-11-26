package httpapi

import "strings"

// Code 39 barcode support for printed answer sheets.
//
// Code 39 is used rather than a QR code because it needs no image dependency
// and can be drawn directly as PDF vector bars. It is a standard, widely
// scannable machine-readable identifier (ISO/IEC 16388). The patterns are the
// nine-element Code 39 table with wide elements represented as two modules.
//
// The encoded value is the submission id — a compact, unique key the app can
// look up — not student personal data.

var code39Patterns = map[rune][]bool{
	'0': {true, false, true, false, false, true, true, false, true, true, false, true},
	'1': {true, true, false, true, false, false, true, false, true, false, true, true},
	'2': {true, false, true, true, false, false, true, false, true, false, true, true},
	'3': {true, true, false, true, true, false, false, true, false, true, false, true},
	'4': {true, false, true, false, false, true, true, false, true, false, true, true},
	'5': {true, true, false, true, false, false, true, true, false, true, false, true},
	'6': {true, false, true, true, false, false, true, true, false, true, false, true},
	'7': {true, false, true, false, false, true, false, true, true, false, true, true},
	'8': {true, true, false, true, false, false, true, false, true, true, false, true},
	'9': {true, false, true, true, false, false, true, false, true, true, false, true},
	'A': {true, true, false, true, false, true, false, false, true, false, true, true},
	'B': {true, false, true, true, false, true, false, false, true, false, true, true},
	'C': {true, true, false, true, true, false, true, false, false, true, false, true},
	'D': {true, false, true, false, true, true, false, false, true, false, true, true},
	'E': {true, true, false, true, false, true, true, false, false, true, false, true},
	'F': {true, false, true, true, false, true, true, false, false, true, false, true},
	'G': {true, false, true, false, true, false, false, true, true, false, true, true},
	'H': {true, true, false, true, false, true, false, false, true, true, false, true},
	'I': {true, false, true, true, false, true, false, false, true, true, false, true},
	'J': {true, false, true, false, true, true, false, false, true, true, false, true},
	'K': {true, true, false, true, false, true, false, true, false, false, true, true},
	'L': {true, false, true, true, false, true, false, true, false, false, true, true},
	'M': {true, true, false, true, true, false, true, false, true, false, false, true},
	'N': {true, false, true, false, true, true, false, true, false, false, true, true},
	'O': {true, true, false, true, false, true, true, false, true, false, false, true},
	'P': {true, false, true, true, false, true, true, false, true, false, false, true},
	'Q': {true, false, true, false, true, false, true, true, false, false, true, true},
	'R': {true, true, false, true, false, true, false, true, true, false, false, true},
	'S': {true, false, true, true, false, true, false, true, true, false, false, true},
	'T': {true, false, true, false, true, true, false, true, true, false, false, true},
	'U': {true, true, false, false, true, false, true, false, true, false, true, true},
	'V': {true, false, false, true, true, false, true, false, true, false, true, true},
	'W': {true, true, false, false, true, true, false, true, false, true, false, true},
	'X': {true, false, false, true, false, true, true, false, true, false, true, true},
	'Y': {true, true, false, false, true, false, true, true, false, true, false, true},
	'Z': {true, false, false, true, true, false, true, true, false, true, false, true},
	'-': {true, false, false, true, false, true, false, true, true, false, true, true},
	'.': {true, true, false, false, true, false, true, false, true, true, false, true},
	' ': {true, false, false, true, true, false, true, false, true, true, false, true},
	'$': {true, false, false, true, false, false, true, false, false, true, false, true},
	'/': {true, false, false, true, false, false, true, false, true, false, false, true},
	'+': {true, false, false, true, false, true, false, false, true, false, false, true},
	'%': {true, false, true, false, false, true, false, false, true, false, false, true},
	'*': {true, false, false, true, false, true, true, false, true, true, false, true},
}

// code39Safe maps a value onto the Code 39 character set. Submission ids are
// already uppercase/digits/hyphen; anything else is replaced so a future id
// format cannot silently produce an unreadable barcode.
func code39Safe(s string) string {
	s = strings.ToUpper(s)
	var b strings.Builder
	for _, r := range s {
		if _, ok := code39Patterns[r]; ok && r != '*' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// drawCode39 paints a Code 39 barcode at (x,y) and returns its width. Each
// encoded value is wrapped in the required * start/stop delimiters, with one
// narrow inter-character gap.
func drawCode39(d *pdfDoc, x, y, module, height float64, content string) float64 {
	if module <= 0 {
		module = 0.5
	}
	data := "*" + code39Safe(content) + "*"
	cx := x
	for i, r := range data {
		if i > 0 {
			cx += module
		}
		pattern, ok := code39Patterns[r]
		if !ok {
			continue
		}
		start := -1
		for j, bar := range pattern {
			if bar && start < 0 {
				start = j
			}
			if !bar && start >= 0 {
				d.fillRect(cx+float64(start)*module, y,
					float64(j-start)*module, height)
				start = -1
			}
		}
		if start >= 0 {
			d.fillRect(cx+float64(start)*module, y,
				float64(len(pattern)-start)*module, height)
		}
		cx += float64(len(pattern)) * module
	}
	return cx - x
}
