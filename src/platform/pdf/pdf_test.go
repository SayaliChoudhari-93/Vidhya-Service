package pdf

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// checkStructure verifies the header, that every xref offset points at its
// object, and that startxref points at the xref table.
func checkStructure(t *testing.T, b []byte) {
	t.Helper()
	require.True(t, bytes.HasPrefix(b, []byte("%PDF-1.4\n")))
	require.True(t, bytes.HasSuffix(b, []byte("%%EOF\n")))
	m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(b)
	require.NotNil(t, m)
	xref, _ := strconv.Atoi(string(m[1]))
	require.True(t, bytes.HasPrefix(b[xref:], []byte("xref\n0 ")))
	lines := strings.Split(string(b[xref:]), "\n")
	n, _ := strconv.Atoi(strings.Fields(lines[1])[1])
	for i := 1; i < n; i++ {
		off, _ := strconv.Atoi(lines[2+i][:10])
		require.True(t, bytes.HasPrefix(b[off:], []byte(strconv.Itoa(i)+" 0 obj\n")), "object %d", i)
	}
	for _, s := range regexp.MustCompile(`(?s)<< /Length (\d+) >>\nstream\n(.*?)endstream`).FindAllSubmatch(b, -1) {
		l, _ := strconv.Atoi(string(s[1]))
		require.Equal(t, l, len(s[2]), "stream length")
	}
}

func TestDocument(t *testing.T) {
	d := New("Receipt (test)")
	d.Text(40, 60, Bold, 16, "Fee receipt")
	d.TextRight(555, 100, Mono, 10, "₹1,500.00")
	d.Line(40, 70, 555, 70, 0.5)
	d.Rect(40, 80, 515, 40, 1)
	d.AddPage()
	d.Text(40, 60, Regular, 10, `a (tricky) \ string`)
	require.Equal(t, 2, d.Pages())
	b := d.Bytes()
	checkStructure(t, b)
	require.Contains(t, string(b), "/Count 2")
	require.Contains(t, string(b), `(a \(tricky\) \\ string) Tj`)
	require.Contains(t, string(b), "(Rs.1,500.00) Tj")
	require.Contains(t, string(b), "/Title (Receipt \\(test\\))")
	// Right-aligned: 11 glyphs x 6pt = 66pt before x=555.
	require.Contains(t, string(b), "489.00 741.89 Td (Rs.1,500.00)")
}

func TestEncode(t *testing.T) {
	require.Equal(t, "Ren\xe9e \x80 \x96 ?? Rs.5", encode("Renée € – अज ₹5"))
	require.Equal(t, "a b", encode("a\tb"))
}

func TestWrap(t *testing.T) {
	require.Equal(t, []string{"the quick", "brown fox", "jumps"}, Wrap("the quick brown fox jumps", 10))
	require.Equal(t, []string{"abcde", "fghij", "k"}, Wrap("abcdefghijk", 5))
	require.Equal(t, []string{"one", "two"}, Wrap("one\ntwo", 20))
	require.Equal(t, []string{""}, Wrap("", 20))
}
