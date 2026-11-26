package httpapi

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// A deliberately small, dependency-free PDF writer for official documents
// (transcripts and report cards). The client renders the rich branded layouts
// on-device; the server's copy exists so a document can be re-downloaded
// identically years later, batched into a ZIP, or produced for a CSV-only
// school with no app. Every value is escaped and every page is deterministic:
// the same snapshot always yields the same bytes.
//
// The layout engine is intentionally plain — Helvetica regular/bold, left
// aligned text, automatic page breaks — because an official record needs to be
// legible and reproducible, not branded. The snapshot carries what is printed.

const (
	pdfPageWidth  = 595.0
	pdfPageHeight = 842.0
	pdfMargin     = 50.0
	pdfTop        = pdfPageHeight - pdfMargin
	pdfBottom     = pdfMargin
)

// pdfText is one printed line with its own size and weight.
type pdfText struct {
	text    string
	size    float64
	bold    bool
	leading float64
}

type pdfDoc struct {
	pages [][]pdfText
	// ops holds raw content-stream operations (lines, circles, positioned
	// labels) for each page, drawn beneath its text block. Official documents
	// are text-only, but a bubble sheet is geometry: the circles must sit where
	// the template says they sit.
	ops [][]string
	y   float64
}

func newPDF() *pdfDoc {
	return &pdfDoc{pages: [][]pdfText{{}}, ops: [][]string{{}}, y: pdfTop}
}

// add appends one line, starting a new page when this one is full.
func (d *pdfDoc) add(text string, size float64, bold bool) {
	leading := math.Max(14, size*1.5)
	if d.y-leading < pdfBottom {
		d.page()
	}
	d.pages[len(d.pages)-1] = append(d.pages[len(d.pages)-1],
		pdfText{text: text, size: size, bold: bold, leading: leading})
	d.y -= leading
}

// line prints body text at 10pt, wrapping long strings.
func (d *pdfDoc) line(format string, args ...any) {
	text := format
	if len(args) > 0 {
		text = fmt.Sprintf(format, args...)
	}
	for _, l := range wrapPDF(text, 92) {
		d.add(l, 10, false)
	}
}

// text prints a value as body text. It exists so dynamic strings never pass
// through printf formatting (and so vet can tell the difference).
func (d *pdfDoc) text(s string) {
	for _, l := range wrapPDF(s, 92) {
		d.add(l, 10, false)
	}
}

// mono prints a pre-aligned row (tables) without re-wrapping: the caller has
// already made the columns fit 92 characters.
func (d *pdfDoc) mono(text string) { d.add(pdfASCII(text), 9.5, false) }

// heading prints a centred-ish document title; the writer cannot measure
// text, so the title is left at the margin but given size and weight.
func (d *pdfDoc) heading(text string) { d.add(pdfASCII(text), 17, true) }

// subheading prints a section title.
func (d *pdfDoc) subheading(text string) { d.add(pdfASCII(text), 12, true) }

func (d *pdfDoc) blank() {
	if d.y-8 < pdfBottom {
		d.page()
		return
	}
	d.pages[len(d.pages)-1] = append(d.pages[len(d.pages)-1],
		pdfText{text: "", size: 10, leading: 8})
	d.y -= 8
}

func (d *pdfDoc) page() {
	d.pages = append(d.pages, []pdfText{})
	d.ops = append(d.ops, []string{})
	d.y = pdfTop
}

// raw appends one content-stream operation to the current page.
func (d *pdfDoc) raw(op string) {
	d.ops[len(d.ops)-1] = append(d.ops[len(d.ops)-1], op)
}

// strokeCircle outlines a circle in PDF user space (origin bottom-left).
func (d *pdfDoc) strokeCircle(x, y, r float64) {
	const k = 0.5522847498307936
	d.raw(fmt.Sprintf("%s %s m", pdfNum(x+r), pdfNum(y)))
	d.raw(fmt.Sprintf("%s %s %s %s %s %s c",
		pdfNum(x+r), pdfNum(y+r*k), pdfNum(x+r*k), pdfNum(y+r),
		pdfNum(x), pdfNum(y+r)))
	d.raw(fmt.Sprintf("%s %s %s %s %s %s c",
		pdfNum(x-r*k), pdfNum(y+r), pdfNum(x-r), pdfNum(y+r*k),
		pdfNum(x-r), pdfNum(y)))
	d.raw(fmt.Sprintf("%s %s %s %s %s %s c",
		pdfNum(x-r), pdfNum(y-r*k), pdfNum(x-r*k), pdfNum(y-r),
		pdfNum(x), pdfNum(y-r)))
	d.raw(fmt.Sprintf("%s %s %s %s %s %s c",
		pdfNum(x+r*k), pdfNum(y-r), pdfNum(x+r), pdfNum(y-r*k),
		pdfNum(x+r), pdfNum(y)))
	d.raw("S")
}

// strokeRect outlines a rectangle in PDF user space.
func (d *pdfDoc) strokeRect(x, y, w, h float64) {
	d.raw(fmt.Sprintf("%s %s %s %s re S", pdfNum(x), pdfNum(y),
		pdfNum(w), pdfNum(h)))
}

// fillRect paints a solid rectangle in PDF user space. Used for barcode bars,
// which must be filled rather than outlined to scan reliably.
func (d *pdfDoc) fillRect(x, y, w, h float64) {
	d.raw(fmt.Sprintf("%s %s %s %s re f", pdfNum(x), pdfNum(y),
		pdfNum(w), pdfNum(h)))
}

// stampPageNumbers adds a centred "Page N of M" footer to every page. Called
// after the document body is complete, when the total is known.
func (d *pdfDoc) stampPageNumbers() {
	n := len(d.pages)
	for i := range d.ops {
		label := fmt.Sprintf("Page %d of %d", i+1, n)
		d.ops[i] = append(d.ops[i], fmt.Sprintf(
			"BT /F1 8 Tf 1 0 0 1 %s 28 Tm (%s) Tj ET",
			pdfNum(pdfPageWidth/2-24), pdfEscape(label)))
	}
}

// labelAt prints one string at an absolute position, without advancing the
// flowing text cursor. Used for sheet labels that belong beside a shape.
func (d *pdfDoc) labelAt(x, y float64, text string, size float64, bold bool) {
	font := "/F1"
	if bold {
		font = "/F2"
	}
	d.raw(fmt.Sprintf("BT %s %s Tf 1 0 0 1 %s %s Tm (%s) Tj ET",
		font, pdfNum(size), pdfNum(x), pdfNum(y), pdfEscape(text)))
}

// pdfASCII makes text safe for the built-in Helvetica font: control
// characters and anything outside printable ASCII become '?', so a stray
// em dash can never corrupt the content stream.
func pdfASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case r >= 32 && r <= 126:
			b.WriteRune(r)
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func wrapPDF(text string, width int) []string {
	text = strings.TrimRight(pdfASCII(text), " ")
	if text == "" {
		return []string{""}
	}
	var out []string
	for len(text) > width {
		cut := strings.LastIndexByte(text[:width+1], ' ')
		if cut <= 0 {
			cut = width
		}
		out = append(out, strings.TrimRight(text[:cut], " "))
		text = strings.TrimLeft(text[cut:], " ")
	}
	if text != "" {
		out = append(out, text)
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

func pdfEscape(s string) string {
	s = pdfASCII(s)
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "(", `\(`)
	s = strings.ReplaceAll(s, ")", `\)`)
	return s
}

func pdfNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// bytes renders the document. A4 portrait, 50pt margins, one text block per
// page. Objects: 1 catalog, 2 pages, 3 Helvetica, 4 Helvetica-Bold, then
// content/page pairs from 5.
func (d *pdfDoc) bytes() []byte {
	if len(d.pages) == 0 {
		d.pages = [][]pdfText{{}}
	}
	objects := make([]string, 0, 4+2*len(d.pages))
	objects = append(objects, `<< /Type /Catalog /Pages 2 0 R >>`)
	var kids []string
	const firstPageObj = 5
	for i := range d.pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", firstPageObj+2*i))
	}
	objects = append(objects, fmt.Sprintf(`<< /Type /Pages /Kids [%s] /Count %d >>`,
		strings.Join(kids, " "), len(d.pages)))
	objects = append(objects, `<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>`)
	objects = append(objects, `<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>`)

	for i, lines := range d.pages {
		contentObj := firstPageObj + 2*i + 1
		var content strings.Builder
		for _, op := range d.ops[i] {
			content.WriteString(op)
			content.WriteString("\n")
		}
		content.WriteString("BT\n")
		content.WriteString(fmt.Sprintf("1 0 0 1 %s %s Tm\n", pdfNum(pdfMargin), pdfNum(pdfTop)))
		for _, l := range lines {
			font := "/F1"
			if l.bold {
				font = "/F2"
			}
			content.WriteString(fmt.Sprintf("%s %s Tf\n", font, pdfNum(l.size)))
			content.WriteString(fmt.Sprintf("%s TL\n", pdfNum(l.leading)))
			content.WriteString("(" + pdfEscape(l.text) + ") Tj\n")
			content.WriteString("T*\n")
		}
		content.WriteString("ET")
		stream := content.String()
		objects = append(objects, fmt.Sprintf(
			`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>`,
			pdfNum(pdfPageWidth), pdfNum(pdfPageHeight), contentObj))
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = buf.Len()
		buf.WriteString(strconv.Itoa(i + 1))
		buf.WriteString(" 0 obj\n")
		buf.WriteString(obj)
		buf.WriteString("\nendobj\n")
	}
	xref := buf.Len()
	buf.WriteString(fmt.Sprintf("xref\n0 %d\n", len(objects)+1))
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		buf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	buf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(objects)+1, xref))
	return buf.Bytes()
}
