package dwg

import "github.com/LeeBhin/dwgconv/internal/bits"

// UnpackProxyStrings separates the string stream of a newer proxy payload
// embedded in a pre-R2007 DWG. Keep unframed data verbatim.
func (b *ProxyEntity) UnpackProxyStrings() {
	n := b.NDataBits
	if n < 17 || n > len(b.DataBits)*8 {
		return
	}
	r := bits.NewReader(b.DataBits)
	if r.Sub(n-1, n).B() == 0 || (n < 33 && uint16(r.Sub(n-17, n-1).RS())&0x8000 != 0) {
		return
	}
	str, end := stringStream(r, n)
	if end < 0 || str.Remaining() <= 0 {
		return
	}
	var data, text bits.Writer
	data.AppendBits(b.DataBits, 0, end)
	text.AppendBits(b.DataBits, str.Pos, str.Remaining())
	b.DataBits, b.NDataBits = data.Bytes(), data.Len()
	b.StrBits, b.NStrBits = text.Bytes(), text.Len()
}

// PackProxyStrings restores the combined data in a container without a
// separate string stream. The trailing length is encoded in bits.
func (b *ProxyEntity) PackProxyStrings() {
	if b.NStrBits == 0 {
		return
	}
	var data, text bits.Writer
	data.AppendBits(b.DataBits, 0, b.NDataBits)
	text.AppendBits(b.StrBits, 0, b.NStrBits)
	appendStringStream(&data, &text)
	b.DataBits, b.NDataBits = data.Bytes(), data.Len()
	b.StrBits, b.NStrBits = nil, 0
}
