// Package pdf writes simple A4 documents (text, lines and boxes) with the
// standard PDF fonts, so receipts and report cards need no third-party
// library. Text outside Windows-1252 cannot be shown by the standard fonts:
// "₹" is written as "Rs." and other characters as "?".
package pdf

import (
	"bytes"
	"fmt"
	"strings"
)

// A4 page size in points.
const (
	PageWidth  = 595.28
	PageHeight = 841.89
)

// Font is one of the four standard fonts the writer embeds by name.
type Font int

// Fonts.
const (
	Regular  Font = iota // Helvetica
	Bold                 // Helvetica-Bold
	Mono                 // Courier, for right-aligned amounts
	MonoBold             // Courier-Bold
)

var fontNames = []string{"Helvetica", "Helvetica-Bold", "Courier", "Courier-Bold"}

// Doc is a document being written. Coordinates are in points from the
// top-left corner of the page.
type Doc struct {
	title string
	pages []*bytes.Buffer
}

// New starts a document with one empty page.
func New(title string) *Doc {
	d := &Doc{title: title}
	d.AddPage()
	return d
}

// AddPage starts a new page; drawing goes to it.
func (d *Doc) AddPage() { d.pages = append(d.pages, &bytes.Buffer{}) }

// Pages is the number of pages.
func (d *Doc) Pages() int { return len(d.pages) }

func (d *Doc) cur() *bytes.Buffer { return d.pages[len(d.pages)-1] }

// Text writes s with its baseline at (x, y).
func (d *Doc) Text(x, y float64, f Font, size float64, s string) {
	fmt.Fprintf(d.cur(), "BT /F%d %.2f Tf %.2f %.2f Td (%s) Tj ET\n", int(f)+1, size, x, PageHeight-y, escape(encode(s)))
}

// TextRight writes s in a mono font so that it ends at x.
func (d *Doc) TextRight(x, y float64, f Font, size float64, s string) {
	if f != Mono && f != MonoBold {
		f = Mono
	}
	w := float64(len(encode(s))) * size * 0.6 // Courier: 600/1000 em per glyph
	d.Text(x-w, y, f, size, s)
}

// Line draws a line.
func (d *Doc) Line(x1, y1, x2, y2, width float64) {
	fmt.Fprintf(d.cur(), "%.2f w %.2f %.2f m %.2f %.2f l S\n", width, x1, PageHeight-y1, x2, PageHeight-y2)
}

// Rect draws a box with its top-left corner at (x, y).
func (d *Doc) Rect(x, y, w, h, width float64) {
	fmt.Fprintf(d.cur(), "%.2f w %.2f %.2f %.2f %.2f re S\n", width, x, PageHeight-y-h, w, h)
}

// Wrap splits s into lines of at most n characters, at spaces when it can.
func Wrap(s string, n int) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			for len([]rune(w)) > n {
				r := []rune(w)
				if line != "" {
					out = append(out, line)
					line = ""
				}
				out = append(out, string(r[:n]))
				w = string(r[n:])
			}
			switch {
			case line == "":
				line = w
			case len([]rune(line))+1+len([]rune(w)) <= n:
				line += " " + w
			default:
				out = append(out, line)
				line = w
			}
		}
		out = append(out, line)
	}
	return out
}

// Bytes renders the document.
func (d *Doc) Bytes() []byte {
	var b bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	nFonts := len(fontNames)
	// 1 catalog, 2 pages, 3.. fonts, then page + contents per page, then info.
	firstPage := 3 + nFonts
	kids := make([]string, len(d.pages))
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", firstPage+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(d.pages)))
	var fontRes []string
	for i, name := range fontNames {
		obj(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding >>", name))
		fontRes = append(fontRes, fmt.Sprintf("/F%d %d 0 R", i+1, 3+i))
	}
	for i, p := range d.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << %s >> >> /Contents %d 0 R >>",
			PageWidth, PageHeight, strings.Join(fontRes, " "), firstPage+2*i+1))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", p.Len(), p.String()))
	}
	obj(fmt.Sprintf("<< /Title (%s) /Producer (Vidhya) >>", escape(encode(d.title))))
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, len(offsets), xref)
	return b.Bytes()
}

// cp1252 has characters at 0x80-0x9F that Latin-1 does not.
var cp1252 = map[rune]byte{'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88,
	'‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95,
	'–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F}

// encode converts s to Windows-1252 bytes for the standard fonts.
func encode(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '₹':
			b.WriteString("Rs.")
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteByte(' ')
		case r >= 0x20 && r < 0x7F, r >= 0xA0 && r <= 0xFF:
			b.WriteByte(byte(r))
		default:
			if c, ok := cp1252[r]; ok {
				b.WriteByte(c)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

// escape makes s safe inside a PDF string literal.
func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s)
}
