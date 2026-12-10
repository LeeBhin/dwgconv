package dwg

import (
	"testing"

	"github.com/LeeBhin/dwgconv/internal/bits"
)

func TestClassVersionBitlongs(t *testing.T) {
	// Build the data stream independently. A small version has the same compact
	// encoding as a bitshort; 256 and values above it exercise the difference.
	var data, names bits.Writer
	data.BS(500)
	data.BS(0)
	for _, s := range []string{"app", "class", "TEST"} {
		names.TU(s)
	}
	data.B(0)
	data.BS(0x1F3)
	for _, n := range []int32{2, 256, 70003, 11, 17} {
		data.BL(n)
	}
	d := bits.NewReader(data.Bytes())
	v := versionOf("AC1032")
	var k Class
	k.code(&codec{Version: v, dat: d, str: bits.NewReader(names.Bytes())})
	if k.Count != 2 || k.DwgVer != 256 || k.MaintVer != 70003 || k.Unk1 != 11 || k.Unk2 != 17 || d.Pos != data.Len() {
		t.Fatalf("decoded %+v, consumed %d of %d data bits", k, d.Pos, data.Len())
	}
}
