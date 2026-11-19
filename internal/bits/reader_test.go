package bits

import "testing"

// BL code 11 is "not used" in the spec but occurs in real files; it reads as 256 like BS (§2.2).
func TestBLCode11ReadsAs256(t *testing.T) {
	r := NewReader([]byte{0xE0}) // 11 (256) 10 (0) 0000
	if v := r.BL(); v != 256 {
		t.Fatalf("BL code 11 = %d, want 256", v)
	}
	if r.Pos != 2 {
		t.Fatalf("BL code 11 consumed %d bits, want 2", r.Pos)
	}
	if v := r.BL(); v != 0 || r.Pos != 4 {
		t.Fatalf("next BL = %d at bit %d, want 0 at bit 4", v, r.Pos)
	}
}

func TestBSAndBLAgreeOnTheShortCodes(t *testing.T) {
	// 01 + 0x7F (127) then 10 (0): both codes mean the same for BS and BL
	data := []byte{0x5F, 0xE0}
	bs, bl := NewReader(data), NewReader(data)
	if a, b := bs.BS(), bl.BL(); int32(a) != 127 || b != 127 {
		t.Fatalf("code 01: BS %d BL %d, want 127", a, b)
	}
	if a, b := bs.BS(), bl.BL(); a != 0 || b != 0 {
		t.Fatalf("code 10: BS %d BL %d, want 0", a, b)
	}
}
