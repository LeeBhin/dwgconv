package dwg

import (
	"bytes"
	"testing"
)

func TestPackedProxyStrings(t *testing.T) {
	for _, n := range []int{0, 3, 32761, 32771} {
		p := ProxyEntity{DataBits: []byte{0xa0}, NDataBits: 3, StrBits: make([]byte, (n+7)/8), NStrBits: n}
		if n > 0 {
			p.StrBits[0] = 0xa0
		}
		data, text := p.DataBits, p.StrBits
		p.PackProxyStrings()
		extra := 17
		if n == 0 {
			extra = 1
		}
		if n >= 32768 {
			extra = 33
		}
		if p.NDataBits != 3+n+extra || p.NStrBits != 0 {
			t.Fatal("incorrect packed proxy bit count")
		}
		p.UnpackProxyStrings()
		if p.NDataBits != 3 || p.NStrBits != n || !bytes.Equal(data, p.DataBits) || !bytes.Equal(text, p.StrBits) {
			t.Fatalf("changed bits in a %d-bit string stream", n)
		}
	}
	p := ProxyEntity{DataBits: []byte{0xff, 0xff, 0xff}, NDataBits: 23}
	p.UnpackProxyStrings()
	if p.NDataBits != 23 || p.NStrBits != 0 {
		t.Fatal("unframed payload was split")
	}
}
