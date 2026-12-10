package dwg

import (
	"bytes"
	"os"
	"reflect"
	"testing"
)

func TestAcDsBinaryPropertiesShareHandle(t *testing.T) {
	records := []AcDsRecord{
		{Handle: 0x30, Schema: AcDsThumbnail, Data: []byte{1, 2, 3}},
		{Handle: 0x30, Schema: AcDsASM, Data: []byte("ASM BinaryFile example")},
		{Handle: 0x44, Schema: AcDsThumbnail, Data: bytes.Repeat([]byte{0xFF, 0}, 130)},
	}
	got, err := ParseAcDs(BuildAcDs(records))
	if err != nil || !reflect.DeepEqual(got, records) {
		t.Fatalf("decoded binary properties: %#v, %v", got, err)
	}
}

// The section of an ODA-written R2018 file with three solids: parse it, rebuild it from the records
// and parse the result again.
func TestAcDsRoundTrip(t *testing.T) {
	b, err := os.ReadFile("testdata/acds_oda_r18.bin")
	if err != nil {
		t.Skip(err)
	}
	m, err := ParseAcDs(b)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint64]int{0x176: 1720, 0x2E1: 8809, 0x37D: 2207}
	if len(m) != len(want) {
		t.Fatalf("records: %d", len(m))
	}
	for _, r := range m {
		if len(r.Data) != want[r.Handle] || r.Schema != AcDsASM || !bytes.HasPrefix(r.Data, []byte("ASM BinaryFile")) {
			t.Errorf("%X: %d bytes", r.Handle, len(r.Data))
		}
	}
	out := BuildAcDs(m)
	if len(out) != len(b) {
		t.Errorf("size %d, ODA %d", len(out), len(b))
	}
	if !bytes.Equal(out, b) {
		i := 0
		for i < len(out) && i < len(b) && out[i] == b[i] {
			i++
		}
		t.Errorf("differs from the ODA section at %#x", i)
	}
	m2, err := ParseAcDs(out)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range m {
		if len(m2) != len(m) || m2[i].Handle != r.Handle || !bytes.Equal(m2[i].Data, r.Data) {
			t.Errorf("%X differs after rebuild", r.Handle)
		}
	}
}
