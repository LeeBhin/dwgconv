package dwg

import "github.com/LeeBhin/dwgconv/internal/bits"

func (b *ProxyEntity) embeddedProxyStreams() (int, *bits.Reader, bool) {
	n := b.NDataBits
	if n < 1 || n > len(b.DataBits)*8 {
		return 0, nil, false
	}
	r := bits.NewReader(b.DataBits)
	if r.Sub(n-1, n).B() == 0 {
		return n - 1, nil, true
	}
	if n < 17 || (n < 33 && uint16(r.Sub(n-17, n-1).RS())&0x8000 != 0) {
		return 0, nil, false
	}
	str, end := stringStream(r, n)
	if end < 0 || str.Remaining() <= 0 {
		return 0, nil, false
	}
	return end, str, true
}

// HasProxyStringFrame reports whether the embedded payload has a valid DWG
// string-stream footer, including the single bit for an absent string stream.
func (b *ProxyEntity) HasProxyStringFrame() bool {
	_, _, ok := b.embeddedProxyStreams()
	return ok
}

// UnpackProxyStrings separates a newer proxy payload embedded in a pre-R2007
// DWG. Keep unframed data verbatim.
func (b *ProxyEntity) UnpackProxyStrings() {
	end, str, ok := b.embeddedProxyStreams()
	if !ok {
		return
	}
	var data, text bits.Writer
	data.AppendBits(b.DataBits, 0, end)
	if str != nil {
		text.AppendBits(b.DataBits, str.Pos, str.Remaining())
	}
	b.DataBits, b.NDataBits = data.Bytes(), data.Len()
	b.StrBits, b.NStrBits = text.Bytes(), text.Len()
}

// PackProxyStrings restores the combined data in a container without a
// separate string stream. The trailing length is encoded in bits.
func (b *ProxyEntity) PackProxyStrings() {
	var data, text bits.Writer
	data.AppendBits(b.DataBits, 0, b.NDataBits)
	text.AppendBits(b.StrBits, 0, b.NStrBits)
	appendStringStream(&data, &text)
	b.DataBits, b.NDataBits = data.Bytes(), data.Len()
	b.StrBits, b.NStrBits = nil, 0
}
