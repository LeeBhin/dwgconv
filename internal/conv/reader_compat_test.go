package conv

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func TestHatchGradientIsPublicOnlyWhenActive(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	h := &dwg.Hatch{Name: "SOLID", SolidFill: true, GradName: "Saved", GradTint: 0.25,
		GradColors: []dwg.HatchGradColor{{RGB: eRGB(0xc2, 0x123456), Unk: 7, ColorB: 3}}}
	o := &dwg.Object{Handle: 10, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: h}
	r := fidelityRecord(t, x, o)
	m := dxf.NewReadMapper(r)
	m.Subclass("AcDbHatch")
	if m.Has(450) || m.Has(470) {
		t.Fatal("solid fill advertised a gradient")
	}
	back := x.importRecord(r, true).Body.(*dwg.Hatch)
	if !slices.Equal(back.GradColors, h.GradColors) || back.GradName != h.GradName || back.GradTint != h.GradTint {
		t.Fatal("lost dormant native settings")
	}
	h.IsGradient, h.GradName = 1, "LINEAR"
	active := fidelityRecord(t, x, o)
	m = dxf.NewReadMapper(active)
	m.Subclass("AcDbHatch")
	at := m.Pos() + slices.IndexFunc(m.Rest(), func(g dxf.Group) bool { return g.Code == 450 })
	if !m.Has(450) || !m.Has(470) {
		t.Fatal("active gradient fields missing")
	}
	r.Groups = append(r.Groups, active.Groups[at:]...)
	back = x.importRecord(r, true).Body.(*dwg.Hatch)
	if back.IsGradient != 1 || back.GradName != "LINEAR" {
		t.Fatal("public gradient edit was not applied")
	}
	// DXFs from older dwgconv versions put dormant fields in the public tail.
	for i := range active.Groups {
		if active.Groups[i].Code == 450 {
			active.Groups[i].Value = "0"
		}
	}
	back = x.importRecord(active, true).Body.(*dwg.Hatch)
	if back.IsGradient != 0 || back.GradName != "LINEAR" {
		t.Fatal("older public gradient tail did not import")
	}
}

func TestWipeoutUsesItsOwnRasterSubclass(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	im := dwg.Image{Clipping: true, ClipBndType: 2, ClipVerts: [][2]float64{{0, 0}, {3, 0}, {3, 1}}, Brightness: 45}
	r := fidelityRecord(t, x, &dwg.Object{Handle: 9, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Wipeout{Image: im}})
	sub := dxf.Group{Code: 100, Value: "AcDbWipeout"}
	idx := slices.Index(r.Groups, sub)
	imageSub := dxf.Group{Code: 100, Value: "AcDbRasterImage"}
	if idx < 0 || slices.Contains(r.Groups, imageSub) || r.Groups[idx+1].Code != 90 {
		t.Fatal("misplaced WIPEOUT subclass")
	}
	m := dxf.NewReadMapper(r)
	m.Subclass("AcDbWipeout")
	if n := m.Count(91, 0); n != 4 {
		t.Fatalf("open polygon exported with %d vertices", n)
	}
	var last [2]float64
	for i := 0; i < 4; i++ {
		m.Point2(14, &last)
	}
	if last != im.ClipVerts[0] {
		t.Fatal("polygon lacks a closing vertex")
	}
	check := func() {
		t.Helper()
		b := x.importRecord(r, true).Body.(*dwg.Wipeout)
		if !b.Clipping || b.Brightness != 45 || !slices.Equal(b.ClipVerts, im.ClipVerts) || b.ImageDefReactor != (dwg.Ref{Code: 3}) {
			t.Fatalf("clipping or reactor changed: %+v", b)
		}
	}
	check()
	r.Groups[idx] = imageSub
	r.Groups = append(r.Groups, sub)
	check()
	regular := fidelityRecord(t, x, &dwg.Object{Handle: 10, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &im})
	if !slices.Contains(regular.Groups, imageSub) || slices.Contains(regular.Groups, sub) {
		t.Fatal("ordinary IMAGE subclass changed")
	}
}

func TestUnnamedBlockUsesSameAliasAtEveryReference(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Handle: 1, Type: 0x30, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 10}, {H: 11}}}})
	d.Add(&dwg.Object{Handle: 10, Type: 0x31, Body: &dwg.BlockHeader{Block: dwg.Ref{H: 20}}})
	d.Add(&dwg.Object{Handle: 11, Type: 0x31, Body: &dwg.BlockHeader{TableEntry: dwg.TableEntry{Name: "DWGCONV_BLOCK_A"}}})
	x := newCtx(d)
	h := fidelityRecord(t, x, d.ByHandle[10])
	b := fidelityRecord(t, x, &dwg.Object{Handle: 20, Type: 4, Owner: dwg.Ref{H: 10}, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Block{}})
	ins := fidelityRecord(t, x, &dwg.Object{Handle: 21, Type: 7, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Insert{InsertCommon: dwg.InsertCommon{BlockHdr: dwg.Ref{H: 10}}}})
	name, _ := h.Value(2)
	if name == "" || name == "DWGCONV_BLOCK_A" {
		t.Fatalf("invalid alias %q", name)
	}
	for _, r := range []*dxf.Record{b, ins} {
		if n, _ := r.Value(2); n != name {
			t.Errorf("%s names %q, want %q", r.Type, n, name)
		}
	}
	if original := storedSymbolName(h, duplicateBlockGroup, name); original != "" {
		t.Fatal("blank native name lost")
	}
	if n := storedSymbolName(h, duplicateBlockGroup, "UserEdit"); n != "UserEdit" {
		t.Fatal("lost block rename")
	}
}

func TestInvalidSymbolNamesRoundTrip(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Handle: 1, Type: 0x30, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 10}}}})
	d.Add(&dwg.Object{Handle: 10, Type: 0x31, Body: &dwg.BlockHeader{TableEntry: dwg.TableEntry{Name: "Valve "}}})
	d.Add(&dwg.Object{Handle: 3, Type: 0x34, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 11}, {H: 12}}}})
	d.Add(&dwg.Object{Handle: 11, Type: 0x35, Body: &dwg.Style{FontName: "simplex.shx"}})
	d.Add(&dwg.Object{Handle: 12, Type: 0x35, Body: &dwg.Style{IsShapeFile: true, FontName: "symbols.shx"}})
	d.Add(&dwg.Object{Handle: 4, Type: 0x44, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 13}}}})
	d.Add(&dwg.Object{Handle: 13, Type: 0x45, Body: &dwg.DimStyle{DIMASZ: 2}})
	d.Add(&dwg.Object{Handle: 2, Type: 0x32, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 14}}}})
	d.Add(&dwg.Object{Handle: 14, Type: 0x33, Body: &dwg.Layer{TableEntry: dwg.TableEntry{Name: "Equipment?"}}})
	x := newCtx(d)
	if x.names[10] != "Valve" || x.names[11] == "" {
		t.Fatalf("unusable DXF names %v", x.names)
	}
	r := fidelityRecord(t, x, d.ByHandle[10])
	if storedSymbolName(r, duplicateBlockGroup, "Valve") != "Valve " {
		t.Fatal("original space was lost")
	}
	r = fidelityRecord(t, x, d.ByHandle[11])
	if b := x.importRecord(r, false).Body.(*dwg.Style); b.Name != "" || b.IsShapeFile {
		t.Fatal("empty native text style changed")
	}
	r = fidelityRecord(t, x, d.ByHandle[12])
	if name, _ := r.Value(2); name != "" {
		t.Fatal("shape file gained a text style name")
	}
	r = fidelityRecord(t, x, d.ByHandle[13])
	if n, _ := r.Value(2); n == "" || x.importRecord(r, false).Body.(*dwg.DimStyle).Name != "" {
		t.Fatal("dimension style lost its alias or native name")
	}
	r = fidelityRecord(t, x, d.ByHandle[14])
	if n, _ := r.Value(2); !validTableName(n) || storedSymbolName(r, duplicateLayerGroup, n) != "Equipment?" {
		t.Fatal("invalid layer name or missing native value")
	}
}

func TestObliqueDimensionsUseCommonSubclass(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	for _, body := range []dwg.Body{&dwg.DimLinear{ExtLineRot: math.Pi / 2}, &dwg.DimAligned{ExtLineRot: math.Pi / 2}} {
		typ := 0x15
		if _, ok := body.(*dwg.DimAligned); ok {
			typ = 0x16
		}
		o := &dwg.Object{Type: typ, Handle: 10, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: body}
		r := fidelityRecord(t, x, o)
		m := dxf.NewReadMapper(r)
		m.Subclass("AcDbDimension")
		if !m.Has(52) {
			t.Fatal("extension-line angle missing from AcDbDimension")
		}
		m.Subclass("AcDbAlignedDimension")
		if m.Has(52) {
			t.Fatal("extension-line angle repeated in the aligned subclass")
		}
		read := func() float64 {
			switch dim := x.importRecord(r, true).Body.(type) {
			case *dwg.DimLinear:
				return dim.ExtLineRot
			case *dwg.DimAligned:
				return dim.ExtLineRot
			}
			t.Fatal("dimension type changed")
			return 0
		}
		if read() != math.Pi/2 {
			t.Fatal("canonical angle changed")
		}
		at := slices.IndexFunc(r.Groups, func(g dxf.Group) bool { return g.Code == 52 })
		r.Groups = slices.Delete(r.Groups, at, at+1)
		pos := slices.Index(r.Groups, dxf.Group{Code: 100, Value: "AcDbAlignedDimension"}) + 1
		r.Groups = slices.Insert(r.Groups, pos, dxf.Group{Code: 52, Value: "45"})
		if read() != math.Pi/4 {
			t.Fatal("older DXF angle was lost")
		}
		r.Groups = slices.Insert(r.Groups, at, dxf.Group{Code: 52, Value: "0"})
		if read() != 0 {
			t.Fatal("edited common angle lost priority")
		}
	}
}

func TestShapeFileStyleKeepsNativeTableReference(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	ref := dwg.Ref{Code: 5, H: 11}
	o := &dwg.Object{Type: 0x35, Handle: 10, Body: &dwg.Style{TableEntry: dwg.TableEntry{XrefBlock: ref}, IsShapeFile: true, FontName: "symbols.shx"}}
	d.Add(o)
	x := newCtx(d)
	r := fidelityRecord(t, x, o)
	if name, _ := r.Value(2); name != "" || x.importRecord(r, false).Body.(*dwg.Style).XrefBlock != ref {
		t.Fatal("shape style lost its reference or acquired a visible text style name")
	}
}

func TestReservedDefpointsLayerPreservesNativePlotFlag(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Type: 0x32, Handle: 1, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 10}}}})
	layer := &dwg.Layer{TableEntry: dwg.TableEntry{Name: "dEfPoInTs"}, Flags: 16}
	d.Add(&dwg.Object{Type: 0x33, Handle: 10, Body: layer})
	x := newCtx(d)
	r := fidelityRecord(t, x, d.ByHandle[10])
	m := dxf.NewReadMapper(r)
	m.Subclass("AcDbLayerTableRecord")
	plot := true
	m.Bool(290, &plot)
	if plot || x.importRecord(r, false).Body.(*dwg.Layer).Flags&16 == 0 {
		t.Fatal("Defpoints needs a nonplotting DXF and its original DWG flag")
	}
	for i := range r.Groups {
		if r.Groups[i].Code == 2 {
			r.Groups[i].Value = "Equipment"
		}
	}
	if x.importRecord(r, false).Body.(*dwg.Layer).Flags&16 != 0 {
		t.Fatal("renaming the layer must respect its public nonplotting flag")
	}
}

func TestOldDWGSolidUsesModernDXFSubclass(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1018", 30))
	for _, typ := range []int{0x25, 0x26, 0x27} {
		o := &dwg.Object{Type: typ, Handle: 10, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Acis{Empty: true}}
		r := fidelityRecord(t, x, o)
		hasSolid := slices.Contains(r.Groups, dxf.Group{Code: 100, Value: "AcDb3dSolid"})
		if hasSolid != (typ == 0x26) {
			t.Fatalf("unexpected 3DSOLID subclass for %s", r.Type)
		}
		if hasSolid {
			m := dxf.NewReadMapper(r)
			m.Subclass("AcDb3dSolid")
			if !m.Has(350) || x.importRecord(r, true).Body.(*dwg.Acis).HistoryID.H != 0 {
				t.Fatal("expected a null history handle for an old DWG solid")
			}
		}
	}
}

func TestDuplicateApplicationNamesKeepXdataHandles(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Type: 0x42, Handle: 1, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 10}, {H: 11}}}})
	for _, h := range []uint64{10, 11} {
		d.Add(&dwg.Object{Type: 0x43, Handle: h, Body: &dwg.AppID{TableEntry: dwg.TableEntry{Name: "App"}}})
	}
	x := newCtx(d)
	apps := []*dxf.Record{{Type: "TABLE", Groups: []dxf.Group{{Code: 2, Value: "APPID"}}}, fidelityRecord(t, x, d.ByHandle[10]), fidelityRecord(t, x, d.ByHandle[11])}
	y := newCtx(dwg.NewDocument("AC1032", 30))
	y.registerNames(&dxf.File{Sections: []*dxf.Section{{Name: "TABLES", Records: apps}}})
	for _, r := range apps[1:] {
		if name := y.importRecord(r, false).Body.(*dwg.AppID).Name; name != "App" {
			t.Fatalf("native app name %q", name)
		}
	}
	data := groupsToEED([]dxf.Group{{Code: 1070, Value: "3"}}, true, d.Text)
	o := &dwg.Object{Handle: 20, Type: 0x13, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Line{}, EED: []dwg.EED{{App: dwg.Ref{H: 11}, Data: data}}}
	r := fidelityRecord(t, x, o)
	name, _ := r.Value(1001)
	if name == "App" || name != x.names[11] {
		t.Fatalf("xdata app was not disambiguated: %q", name)
	}
	got := y.importRecord(r, true)
	if len(got.EED) != 1 || got.EED[0].App.H != 11 || !bytes.Equal(got.EED[0].Data, data) {
		t.Fatal("xdata application or data changed")
	}
}

func TestNullHeaderTextStyleOmitsEmptyVariable(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	x.addName("STYLE", "Notes", 11)
	h := dwg.HeaderDefaults()
	var buf bytes.Buffer
	w := dxf.NewWriter(&buf)
	x.exportHeader(w, h, headerInfo{})
	w.Str(0, "EOF")
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	f, err := dxf.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	sec := f.Section("HEADER")
	for _, r := range sec.Records {
		if r.Type == "$TEXTSTYLE" {
			t.Fatal("null current text style emitted an empty variable")
		}
	}
	if got := x.importHeader(sec).Vars.TEXTSTYLE.H; got != 0 {
		t.Fatalf("imported null style as %X", got)
	}
	sec.Records = append(sec.Records, &dxf.Record{Type: "$TEXTSTYLE", Groups: []dxf.Group{{Code: 7, Value: "Notes"}}})
	if got := x.importHeader(sec).Vars.TEXTSTYLE.H; got != 11 {
		t.Fatalf("edited current text style resolves to %X", got)
	}
}

func TestModelDocViewStyleDisplayName(t *testing.T) {
	for _, ver := range []string{"AC1027", "AC1032"} {
		d := dwg.NewDocument(ver, 30)
		d.Add(&dwg.Object{Handle: 3, Body: &dwg.Dictionary{Names: []string{"Assembly"}, Items: []dwg.Ref{{H: 5}}}})
		x := newCtx(d)
		for _, body := range []dwg.Body{&dwg.SectionViewStyle{}, &dwg.DetailViewStyle{}} {
			r := fidelityRecord(t, x, &dwg.Object{Handle: 5, Owner: dwg.Ref{H: 3}, Body: body})
			m := dxf.NewReadMapper(r)
			m.Subclass("AcDbModelDocViewStyle")
			var name string
			m.Str(300, &name)
			if name != "Assembly" {
				t.Fatalf("%s %s public name %q", ver, r.Type, name)
			}
			for _, edit := range []bool{false, true} {
				if edit {
					r.Groups[m.Pos()-1].Value = "Renamed"
				}
				back := x.importRecord(r, false)
				var base dwg.ModelDocViewStyle
				switch b := back.Body.(type) {
				case *dwg.SectionViewStyle:
					base = b.ModelDocViewStyle
				case *dwg.DetailViewStyle:
					base = b.ModelDocViewStyle
				}
				want := ""
				if edit && d.Version.R2018 {
					want = "Renamed"
				}
				if base.Description != want || base.Name != "" {
					t.Fatalf("%s %s native name/description %q/%q", ver, r.Type, base.Name, base.Description)
				}
			}
		}
	}
}

func TestFixedProxyStoredInAnOlderDrawing(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1018", 30))
	x.outVersion = "AC1018"
	b := &dwg.ProxyEntity{ClassID: 650, DrawingFmt: 29 | 38<<16, DataBits: []byte{0xa0}, NDataBits: 3, StrBits: []byte{0xc0}, NStrBits: 2}
	b.PackProxyStrings()
	o := &dwg.Object{Type: 498, Handle: 12, IsEntity: true, Ent: &dwg.EntityCommon{HasGraphic: true, Graphic: []byte{3, 2, 1}}, Body: b}
	r := fidelityRecord(t, x, o)
	m := dxf.NewReadMapper(r)
	m.Subclass("AcDbProxyEntity")
	if m.Count(71, 0) != 29 || m.Count(97, 0) != 38 || m.Count(160, 0) != 3 || m.Count(162, 0) != 2 || m.Count(161, 0) != 3 {
		t.Fatal("packed proxy streams or graphics not exported in the DXF layout")
	}
	got := x.importRecord(r, true)
	if got == nil || got.Type != 498 || x.importErr != nil {
		t.Fatalf("fixed proxy became a raw class: %v", x.importErr)
	}
	p := got.Body.(*dwg.ProxyEntity)
	if p.DrawingFmt != b.DrawingFmt || p.NDataBits != b.NDataBits || !bytes.Equal(p.DataBits, b.DataBits) || p.NStrBits != 0 || !bytes.Equal(got.Ent.Graphic, o.Ent.Graphic) {
		t.Fatal("packed DWG payload, format or graphics changed")
	}
	legacy := &dxf.Record{Type: "ACAD_PROXY_ENTITY", Groups: []dxf.Group{
		{Code: 5, Value: "C"}, {Code: 100, Value: "AcDbEntity"}, {Code: 100, Value: "AcDbProxyEntity"},
		{Code: 90, Value: "498"}, {Code: 91, Value: "650"}, {Code: 92, Value: "1"}, {Code: 310, Value: "02"},
		{Code: 93, Value: "3"}, {Code: 310, Value: "A0"}, {Code: 94, Value: "0"}, {Code: 95, Value: "25"}, {Code: 70, Value: "0"},
	}}
	got = x.importRecord(legacy, true)
	p = got.Body.(*dwg.ProxyEntity)
	if p.DrawingFmt != 25 || p.NDataBits != 3 || !bytes.Equal(p.DataBits, []byte{0xa0}) || !bytes.Equal(got.Ent.Graphic, []byte{2}) {
		t.Fatal("legacy fixed proxy streams not read")
	}
}

func TestRawProxyKeepsGraphicsSeparateFromClassData(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	x.outVersion = "AC1032"
	graphics := []byte{5, 4, 3}
	raw := &dwg.RawBody{Data: []byte{0x80}, DataBits: 1, Str: []byte{0xa0}, StrBits: 3}
	o := &dwg.Object{Type: 500, Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{HasGraphic: true, Graphic: graphics}, Body: raw}
	r := fidelityRecord(t, x, o)
	m := dxf.NewReadMapper(r)
	m.Subclass("AcDbEntity")
	if m.Has(160) {
		t.Fatal("graphics emitted before the proxy subclass")
	}
	m.Subclass("AcDbProxyEntity")
	var format int16
	m.Int16(70, &format)
	at := m.Pos()
	if !m.Peek(160) {
		t.Fatal("missing graphics after the proxy header")
	}
	check := func() {
		t.Helper()
		back := x.importRecord(r, true)
		if back == nil || x.importErr != nil || !bytes.Equal(back.Ent.Graphic, graphics) {
			t.Fatalf("proxy graphics: %v", x.importErr)
		}
		payload := back.Body.(*dwg.RawBody)
		if !bytes.Equal(payload.Data, raw.Data) || !bytes.Equal(payload.Str, raw.Str) || payload.DataBits != 1 || payload.StrBits != 3 {
			t.Fatal("raw proxy data or strings changed")
		}
	}
	check()
	// Previously exported DXFs put the same two groups at the end of AcDbEntity.
	i := slices.Index(r.Groups, dxf.Group{Code: 100, Value: "AcDbProxyEntity"})
	legacy := slices.Clone(r.Groups[:i])
	legacy = append(legacy, r.Groups[at:at+2]...)
	legacy = append(legacy, r.Groups[i:at]...)
	r.Groups = append(legacy, r.Groups[at+2:]...)
	check()
}
