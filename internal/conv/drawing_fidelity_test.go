package conv

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/container"
	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func TestLinetypeTextOffsets(t *testing.T) {
	for _, tc := range []struct {
		wide   bool
		labels []string
		second int16
	}{
		{true, []string{"배관🚰", "B", "🚰"}, 5}, // two BMP code units, a surrogate pair, then NUL
		{false, []string{"café", "B", "fé"}, 5},
	} {
		text := dwg.TextCodecFor(30)
		b := dwg.Ltype{Dashes: []dwg.LtypeDash{{ShapeFlag: 2}, {ShapeFlag: 0}, {ShapeFlag: 2}, {ShapeFlag: 2}}}
		if !dLtypeBuildArea(&b, tc.labels, tc.wide, text) || b.Dashes[2].ShapeCode != tc.second {
			t.Fatalf("wide=%v: dash offsets %+v", tc.wide, b.Dashes)
		}
		for i, d := range []int{0, 2, 3} {
			if s := dLtypeText(b.StringArea, int(b.Dashes[d].ShapeCode), tc.wide, text); s != tc.labels[i] {
				t.Errorf("dash %d: %q, want %q", d, s, tc.labels[i])
			}
		}
		if dLtypeBuildArea(&b, []string{strings.Repeat("A", 256), "B", "C"}, tc.wide, text) {
			t.Fatal("accepted a label without room for its terminator")
		}
	}
}

func TestCubicFitControls(t *testing.T) {
	pts := [][3]float64{{0, 0, 0}, {1, 1, 0}, {2, 0, 0}}
	knots, ctrl := cubicFitControls(pts)
	wantKnots := []float64{0, 0, 0, 0, math.Sqrt2, 2 * math.Sqrt2, 2 * math.Sqrt2, 2 * math.Sqrt2, 2 * math.Sqrt2}
	wantCtrl := [][3]float64{{0, 0, 0}, {1.0 / 3, 0.5, 0}, {1, 1.5, 0}, {5.0 / 3, 0.5, 0}, {2, 0, 0}}
	if len(knots) != len(wantKnots) || len(ctrl) != len(wantCtrl) {
		t.Fatalf("got knots %v, controls %v", knots, ctrl)
	}
	for i, v := range wantKnots {
		if math.Abs(knots[i]-v) > 1e-12 {
			t.Errorf("knot %d: %g, want %g", i, knots[i], v)
		}
	}
	for i, p := range wantCtrl {
		for axis, v := range p {
			if math.Abs(ctrl[i][axis]-v) > 1e-12 {
				t.Errorf("control %d: %v, want %v", i, ctrl[i], p)
			}
		}
	}
	if k, c := cubicFitControls([][3]float64{pts[0], pts[1], pts[1], pts[2]}); k != nil || c != nil {
		t.Fatalf("repeated fit point produced %v, %v", k, c)
	}
}

func TestDistinctArcAnglesSurviveDXF(t *testing.T) {
	start := math.Pi / 2
	end := math.Nextafter(start, math.Inf(1))
	var buf bytes.Buffer
	w := dxf.NewWriter(&buf)
	m := dxf.NewWriteMapper(w)
	m.Angle(50, &start)
	m.AngleDef(51, &end, 0)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	read := dxf.NewReadMapper(&dxf.Record{Groups: parseGroups(buf.String())})
	var a, b float64
	read.Angle(50, &a)
	read.AngleDef(51, &b, 0)
	if a != start || b != end {
		t.Fatalf("arc [%g, %g] became [%g, %g]", start, end, a, b)
	}
}

func TestHatchEllipseQuadrants(t *testing.T) {
	// A full turn and a near-full turn select different hatch boundaries.
	for i := -4; i <= 8; i++ {
		angle := float64(i) * (math.Pi / 2)
		if bEllipseParam(angle, 0.10) != angle || bEllipseGeo(angle, 0.10) != angle {
			t.Errorf("ellipse boundary moved off axis at %g radians", angle)
		}
	}
}

func TestAcDsPropertyOrder(t *testing.T) {
	f := &dxf.File{Sections: []*dxf.Section{{Name: "ACDSDATA", Records: []*dxf.Record{
		{Type: "ACDSRECORD", Groups: []dxf.Group{{Code: 2, Value: "Thumbnail_Data"}, {Code: 310, Value: "1234"},
			{Code: 2, Value: "AcDbDs::ID"}, {Code: 320, Value: "A"}, {Code: 2, Value: "ASM_Data"}, {Code: 310, Value: "AB"}, {Code: 310, Value: "CD"}}},
	}}}}
	x := &ctx{}
	x.importAcds(f)
	if !bytes.Equal(x.thumbnails[10], []byte{0x12, 0x34}) || !bytes.Equal(x.asm[10], []byte{0xAB, 0xCD}) {
		t.Fatalf("binary properties: %x, %x", x.thumbnails[10], x.asm[10])
	}
}

func TestNativeControlCarrier(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.File = &container.File{Version: "AC1032"}
	root := &dwg.Object{Handle: 1, Type: 0x2A, Body: &dwg.Dictionary{}}
	d.Add(root)
	control := &dwg.Object{Handle: 12, Type: 0x46, Owner: dwg.Ref{Code: 4}, XDicMiss: true, Body: &dwg.TableControl{}}
	control.Raw = control.Encode(d.Version, d.Text)
	d.Add(control)
	x := &ctx{d: d, hdr: &dwg.Header{}, outVersion: "AC1032"}
	x.hdr.Vars.DictNamedObjects.H = root.Handle
	x.prepareDXFObjects()
	carrier := x.d.ByHandle[control.Handle]
	if carrier.Type != 0x4F || carrier.Owner.H != root.Handle || len(eDict(root).Items) != 0 || d.ByHandle[control.Handle] != control {
		t.Fatal("expected a dictionary-owned XRECORD in the export copy")
	}
	x.outVersion = "AC1027"
	x.restoreUnownedControls()
	if carrier.Type != 0x4F {
		t.Fatal("restored a control into another version")
	}
	x.outVersion = "AC1032"
	x.restoreUnownedControls()
	if carrier.Type != control.Type || !bytes.Equal(carrier.Raw, control.Raw) || len(eDict(x.d.ByHandle[root.Handle]).Items) != 0 {
		t.Fatal("failed to restore the original control and dictionary")
	}
	broken := bytes.Clone(control.Raw)
	broken[len(broken)-1] ^= 1
	if d.DecodeUnownedControl(broken, control.Handle) != nil || d.DecodeUnownedControl(control.Raw, 99) != nil {
		t.Fatal("accepted a changed control")
	}
}

func TestTableStyleExtensionPreservesEntries(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	dict := &dwg.Dictionary{Names: []string{"Existing"}, Items: []dwg.Ref{{Code: 2, H: 12}}}
	d.Add(&dwg.Object{Handle: 10, Type: 0x2A, Body: dict})
	style := &dwg.TableStyle{CellStyles: []dwg.CellStyle{{ID: 22, Name: "Custom", Margins: [6]float64{2, 3}, MarginOverride: 1}}}
	d.Add(&dwg.Object{Handle: 11, XDic: dwg.Ref{Code: 3, H: 10}, Body: style})
	d.Add(&dwg.Object{Handle: 1, Type: 0x2a, Body: &dwg.Dictionary{}})
	x := &ctx{d: d, hdr: &dwg.Header{}}
	x.hdr.Vars.DictNamedObjects.H = 1
	x.hdr.Vars.HANDSEED.H = 30
	x.prepareDXFObjects()
	exportDict := eDict(x.d.ByHandle[10])
	if !slices.Equal(dict.Names, []string{"Existing"}) || !slices.Equal(exportDict.Names, []string{"Existing", cellStyleMapKey}) {
		t.Fatalf("dictionary entries: source %v, exported %v", dict.Names, exportDict.Names)
	}
	m := x.d.ByHandle[cellStyleMapHandle(exportDict)]
	if m == nil || m.Owner.H != 10 || len(m.Body.(*dwg.CellStyleMap).CellStyles) != 1 {
		t.Fatal("missing cell style map")
	}
	root := eDict(x.d.ByHandle[1])
	if len(root.Names) != 1 || root.Names[0] != "ACDB_RECOMPOSE_DATA" {
		t.Fatal("missing table style recomposition record")
	}
	rec := x.d.ByHandle[root.Items[0].H].Body.(*dwg.XRecord)
	got := eXRecordGroups(rec.Data, d.Version.R2007, d.Text)
	if !slices.Equal(got, []dxf.Group{{Code: 90, Value: "1"}, {Code: 330, Value: "B"}}) {
		t.Fatalf("recomposition groups: %v", got)
	}
	// Simulate the classic DXF TABLESTYLE import before attaching the richer map.
	imported := &dwg.TableStyle{}
	copyStyle := *x.d.ByHandle[11]
	copyStyle.Body = imported
	x.d.Objects[1] = &copyStyle
	x.d.ByHandle[11] = &copyStyle
	x.restoreTableStyleMaps()
	if len(imported.CellStyles) != 1 || imported.CellStyles[0].Name != "Custom" || imported.CellStyles[0].Margins[1] != 3 {
		t.Fatalf("cell style data lost: %+v", imported.CellStyles)
	}
}
