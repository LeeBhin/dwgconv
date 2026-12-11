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

func fidelityRecord(t *testing.T, x *ctx, o *dwg.Object) *dxf.Record {
	t.Helper()
	var buf bytes.Buffer
	w := dxf.NewWriter(&buf)
	if !x.exportRecord(w, o) {
		t.Fatalf("could not export %T", o.Body)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	g := parseGroups(buf.String())
	return &dxf.Record{Type: g[0].Value, Groups: g[1:]}
}

func TestBlockDescriptionIsEditable(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	h := &dwg.BlockHeader{TableEntry: dwg.TableEntry{Name: "Valve"}, Description: "Normally closed"}
	d.Add(&dwg.Object{Type: 0x31, Handle: 10, Body: h})
	x := newCtx(d)
	r := fidelityRecord(t, x, &dwg.Object{Type: 4, Handle: 11, IsEntity: true, Owner: dwg.Ref{Code: 4, H: 10}, Ent: &dwg.EntityCommon{}, Body: &dwg.Block{Name: h.Name}})
	if got, _ := r.Value(4); got != h.Description {
		t.Fatalf("exported block description %q", got)
	}
	for i := range r.Groups {
		if r.Groups[i].Code == 4 {
			r.Groups[i].Value = "Normally open"
		}
	}
	x.importRecord(r, true)
	if h.Description != "Normally open" {
		t.Fatalf("imported block description %q", h.Description)
	}
}

func TestModernTableKeepsRichContentAndRespectsGridEdits(t *testing.T) {
	d := dwg.NewDocument("AC1024", 30)
	d.File = &container.File{Version: "AC1024"}
	d.Classes.Classes = []dwg.Class{{Num: 500, DXFName: "ACAD_TABLE", ItemClass: 0x1F2}}
	table := &dwg.Table{
		Scale: [3]float64{1, 1, 1}, Extrusion: [3]float64{0, 0, 1}, HorDir: [3]float64{1, 0, 0},
		Unknown38: 6, HasBreak: 1, Break: dwg.TableBreak{Options: 1, Spacing: 2},
		Content: dwg.TableContent{
			Columns: []dwg.TableColumn{{Name: "Parts", Width: 12}},
			Rows: []dwg.ContentRow{{Height: 4, Cells: []dwg.ContentCell{{Contents: []dwg.CellContent{
				{Type: 1, Value: dwg.TableValue{Flags: 6, DataType: 4, Str: "First"}},
				{Type: 1, Value: dwg.TableValue{Flags: 6, DataType: 4, Str: "Second"}},
			}}}}},
		},
	}
	src := newCtx(d)
	r := fidelityRecord(t, src, &dwg.Object{Type: 500, Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: table})
	// Changing the insertion point leaves the grid and native content intact.
	for i := range r.Groups {
		if r.Groups[i].Code == 10 {
			r.Groups[i].Value = "25.0"
			break
		}
	}
	for _, version := range []string{"AC1024", "AC1032"} {
		dest := dwg.NewDocument(version, 30)
		dest.Classes = d.Classes
		x := newCtx(dest)
		x.outVersion = version
		b := x.importRecord(r, true).Body.(*dwg.Table)
		cell := b.Content.Rows[0].Cells[0]
		if b.InsPt[0] != 25 || b.Unknown38 != 6 || b.Break.Spacing != 2 || b.Content.Columns[0].Name != "Parts" ||
			len(cell.Contents) != 2 || cell.Contents[1].Value.Str != "Second" {
			t.Fatalf("%s: position, breaks or rich content changed", version)
		}
	}
	for i := range r.Groups {
		if r.Groups[i].Code == 142 {
			r.Groups[i].Value = "20.0"
		}
	}
	if b := src.importRecord(r, true).Body.(*dwg.Table); b.Content.Columns[0].Width != 20 {
		t.Fatal("stored table content replaced an edited column")
	}
}

func TestTextKeepsItsStyleWhenStyleNamesCollide(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	control := &dwg.TableControl{Entries: []dwg.Ref{{H: 11}, {H: 10}, {H: 12}}}
	d.Add(&dwg.Object{Type: 0x34, Handle: 1, Body: control})
	for i, name := range []string{"standard", "Standard", "STANDARD"} {
		style := &dwg.Style{TableEntry: dwg.TableEntry{Name: name}, IsShapeFile: i == 2}
		d.Add(&dwg.Object{Type: 0x35, Handle: uint64(10 + i), Body: style})
	}
	x := newCtx(d)
	styles := []*dxf.Record{{Type: "TABLE", Groups: []dxf.Group{{Code: 2, Value: "STYLE"}}}}
	for _, ref := range control.Entries {
		styles = append(styles, fidelityRecord(t, x, d.ByHandle[ref.H]))
	}
	y := newCtx(dwg.NewDocument("AC1032", 30))
	y.registerNames(&dxf.File{Sections: []*dxf.Section{{Name: "TABLES", Records: styles}}})
	for _, r := range styles[1:] {
		o := y.importRecord(r, false)
		y.d.Add(o)
		if o.Body.(*dwg.Style).Name != d.ByHandle[o.Handle].Body.(*dwg.Style).Name {
			t.Fatalf("style %X lost its stored name", o.Handle)
		}
	}
	for _, ref := range control.Entries {
		a := &dwg.Text{}
		a.Style = ref
		r := fidelityRecord(t, x, &dwg.Object{Type: 1, Handle: 21, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: a})
		if got := y.importRecord(r, true).Body.(*dwg.Text).Style.H; got != ref.H {
			t.Fatalf("imported text style %X, want %X", got, ref.H)
		}
		if ref.H == 12 {
			for i := range r.Groups {
				if r.Groups[i].Code == 7 {
					r.Groups[i].Value = x.names[10]
				}
			}
			if got := y.importRecord(r, true).Body.(*dwg.Text).Style.H; got != 10 {
				t.Fatalf("imported edited text style %X", got)
			}
		}
	}
}

func TestDuplicateBlockNamesKeepBothInsertTargets(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Type: 0x30, Handle: 1, Body: &dwg.TableControl{Entries: []dwg.Ref{{H: 12}, {H: 10}, {H: 11}}}})
	for i, n := range []string{"valve", "DWGCONV_BLOCK_A", "VALVE"} {
		h := uint64(10 + i)
		d.Add(&dwg.Object{Type: 0x31, Handle: h, Body: &dwg.BlockHeader{TableEntry: dwg.TableEntry{Name: n}, Block: dwg.Ref{H: h + 20}}})
	}
	x := newCtx(d)
	alias := x.names[10]
	if alias == "valve" || alias == "DWGCONV_BLOCK_A" || x.names[12] != "VALVE" {
		t.Fatal(x.names)
	}
	rec := func(o *dwg.Object) *dxf.Record {
		var buf bytes.Buffer
		w := dxf.NewWriter(&buf)
		if !x.exportRecord(w, o) {
			t.Fatal("could not export object")
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		groups := parseGroups(buf.String())
		return &dxf.Record{Type: groups[0].Value, Groups: groups[1:]}
	}
	headers := []*dxf.Record{{Type: "TABLE", Groups: []dxf.Group{{Code: 2, Value: "BLOCK_RECORD"}}}, rec(d.ByHandle[12]), rec(d.ByHandle[10]), rec(d.ByHandle[11])}
	y := newCtx(dwg.NewDocument("AC1032", 30))
	y.registerNames(&dxf.File{Sections: []*dxf.Section{{Name: "TABLES", Records: headers}}})
	for _, r := range headers[1:] {
		y.d.Add(y.importRecord(r, false))
	}
	for _, h := range []uint64{10, 12} {
		o := &dwg.Object{Type: 7, Handle: h + 50, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Insert{InsertCommon: dwg.InsertCommon{BlockHdr: dwg.Ref{Code: 5, H: h}, Scale: [3]float64{1, 1, 1}}}}
		r := rec(o)
		if name, _ := r.Value(2); name != x.names[h] || y.importRecord(r, true).Body.(*dwg.Insert).BlockHdr.H != h {
			t.Fatalf("wrong INSERT target %X", h)
		}
	}
	b := y.d.ByHandle[10].Body.(*dwg.BlockHeader)
	b.Block.H = 30
	begin := &dwg.Block{Name: alias}
	y.d.Add(&dwg.Object{Handle: 30, Body: begin})
	y.restoreDuplicateBlockNames()
	if b.Name != "valve" || begin.Name != "valve" {
		t.Fatalf("stored block names %q/%q", b.Name, begin.Name)
	}
	b.Name = "edited"
	y.restoreDuplicateBlockNames()
	if b.Name != "edited" {
		t.Fatal("lost edited block name")
	}
}

func TestDataStoreFlagFollowsExternalGeometry(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	x.asm = map[uint64][]byte{42: []byte("external modeler data")}
	r := &dxf.Record{Type: "REGION", Groups: []dxf.Group{{Code: 5, Value: "2A"}, {Code: 100, Value: "AcDbEntity"}, {Code: 100, Value: "AcDbModelerGeometry"}, {Code: 290, Value: "0"}}}
	if got := x.importRecord(r, true); !got.HasDS {
		t.Fatal("missing data-store flag for external geometry")
	}
	r.Groups = append([]dxf.Group{{Code: 102, Value: noDataStoreFlagGroup}, {Code: 102, Value: "}"}}, r.Groups...)
	if got := x.importRecord(r, true); got.HasDS {
		t.Fatal("discarded explicit native data-store flag")
	}
	x.asm = nil
	if got := x.importRecord(r, true); got.HasDS {
		t.Fatal("data-store flag without external data")
	}
}

func TestClosedSplineKeepsItsNativePeriodicityAndEditingMethod(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	curve := &dwg.Spline{Scenario: 1, Flags1: 4, KnotParam: 15, Degree: 1, Closed: true, Periodic: true,
		Knots: []float64{0, 0, 1, 1}, CtrlPts: [][3]float64{{0, 0, 0}, {2, 0, 0}}}
	r := fidelityRecord(t, x, &dwg.Object{Type: 0x24, Handle: 21, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: curve})
	b := x.importRecord(r, true).Body.(*dwg.Spline)
	if !b.Closed || !b.Periodic || b.Flags1 != 4 || !slices.Equal(b.CtrlPts, curve.CtrlPts) {
		t.Fatal("native spline form changed")
	}
	for i := range r.Groups {
		if r.Groups[i].Code == 70 {
			r.Groups[i].Value = "24" // planar, linear, open curve
		}
	}
	b = x.importRecord(r, true).Body.(*dwg.Spline)
	if b.Closed || b.Periodic || b.Flags1 != 0 {
		t.Fatal("did not honor the edited DXF spline flags")
	}
}

func TestOleFrameKeepsNativeModeAndData(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1018", 30))
	frame := &dwg.Ole2Frame{Flags: 2, Mode: 1, Unknown: 2, Data: []byte{3, 2, 1}}
	r := fidelityRecord(t, x, &dwg.Object{Type: 0x4a, Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: frame})
	b := x.importRecord(r, true).Body.(*dwg.Ole2Frame)
	if b.Mode != 1 || b.Unknown != 2 || !bytes.Equal(b.Data, frame.Data) {
		t.Fatal("OLE frame mode or payload changed")
	}
}

func TestMTextHeightAndMaterialDataShareOneApplication(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1018", 30))
	x.addName("APPID", "ACAD", 12)
	r := &dxf.Record{Type: "MTEXT", Groups: []dxf.Group{{Code: 5, Value: "2A"}, {Code: 100, Value: "AcDbEntity"}, {Code: 100, Value: "AcDbMText"}, {Code: 46, Value: "2.5"}, {Code: 1, Value: "sample"}, {Code: 1001, Value: "ACAD"}, {Code: 1000, Value: "RTMaterial"}, {Code: 1005, Value: "0"}}}
	got := x.importRecord(r, true)
	if len(got.EED) != 1 || got.EED[0].App.H != 12 {
		t.Fatalf("expected a single ACAD application, got %d", len(got.EED))
	}
	gs, ok := eedToGroups(got.EED[0].Data, false, x.d.Text)
	if !ok || len(acadBlock(x, got, "ACAD_MTEXT_DEFINED_HEIGHT")) != 2 || !slices.Contains(gs, dxf.Group{Code: 1000, Value: "RTMaterial"}) {
		t.Fatal("height or material data missing")
	}
}

func TestBottomAlignedLegacyMTextColumn(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1024", 30))
	x.addName("APPID", "ACAD", 12)
	b := &dwg.MText{Value: "P-123", RectWidth: 2, TextHeight: 1, ExtWidth: 3, ExtHeight: 1.2, Attachment: 7,
		DrawingDir: 5, XAxis: [3]float64{1, 0, 0}, Extrusion: [3]float64{0, 0, 1}}
	o := &dwg.Object{Type: 0x2c, Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: b}
	data := []dxf.Group{g70(75), g70(2), g70(79), g70(0), g70(76), g70(1), g70(78), g70(0),
		g70(48), g40(2), g70(49), g40(1), g70(50), g70(1), g40(0)}
	addACADBlock(x, o, "ACAD_MTEXT_COLUMN_INFO", data)
	r := fidelityRecord(t, x, o)
	if _, embedded := r.Value(101); embedded || !slices.Contains(r.Groups, dxf.Group{Code: 1000, Value: "ACAD_MTEXT_COLUMN_INFO_BEGIN"}) {
		t.Fatal("a zero-height legacy column was expanded into a native column")
	}
	for _, version := range []string{"AC1024", "AC1032"} {
		target := newCtx(dwg.NewDocument(version, 30))
		target.addName("APPID", "ACAD", 12)
		got := target.importRecord(r, true)
		text := got.Body.(*dwg.MText)
		if text.RectWidth != b.RectWidth || text.ExtWidth != b.ExtWidth || text.ExtHeight != b.ExtHeight ||
			!slices.Equal(acadBlock(target, got, "ACAD_MTEXT_COLUMN_INFO"), data) {
			t.Fatalf("%s lost the original sizes or column settings", version)
		}
		out := fidelityRecord(t, target, got)
		_, embedded := out.Value(101)
		_, width := out.Value(42)
		_, height := out.Value(43)
		if embedded || !width || !height {
			t.Fatalf("%s changed the column representation on the next export", version)
		}
	}
	o.EED = nil
	data[len(data)-1] = g40(5)
	addACADBlock(x, o, "ACAD_MTEXT_COLUMN_INFO", data)
	if _, embedded := fidelityRecord(t, x, o).Value(101); embedded {
		t.Fatal("a single legacy column with a positive height was expanded")
	}
	o.EED = nil
	data[5], data[len(data)-2] = g70(2), g70(2)
	data = append(data, g40(7))
	addACADBlock(x, o, "ACAD_MTEXT_COLUMN_INFO", data)
	if _, embedded := fidelityRecord(t, x, o).Value(101); !embedded {
		t.Fatal("a multicolumn layout lost its native DXF representation")
	}
}

func TestDuplicateLayerNamesKeepEntityReferences(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	control := &dwg.TableControl{Entries: []dwg.Ref{{H: 12}, {H: 10}, {H: 11}}}
	d.Add(&dwg.Object{Type: 0x32, Handle: 1, Body: control})
	for i, name := range []string{"0", "DWGCONV_LAYER_A", "0"} {
		d.Add(&dwg.Object{Type: 0x33, Handle: uint64(10 + i), Body: &dwg.Layer{TableEntry: dwg.TableEntry{Name: name}}})
	}
	x := newCtx(d)
	alias := x.names[10]
	if alias == "0" || alias == "DWGCONV_LAYER_A" || x.names[12] != "0" {
		t.Fatalf("layer table names %v", x.names)
	}
	toRecord := func(o *dwg.Object) *dxf.Record {
		var data bytes.Buffer
		w := dxf.NewWriter(&data)
		x.exportRecord(w, o)
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		g := parseGroups(data.String())
		return &dxf.Record{Type: g[0].Value, Groups: g[1:]}
	}
	layers := []*dxf.Record{{Type: "TABLE", Groups: []dxf.Group{{Code: 2, Value: "LAYER"}}}}
	for _, r := range control.Entries {
		layers = append(layers, toRecord(d.ByHandle[r.H]))
	}
	y := newCtx(dwg.NewDocument("AC1032", 30))
	y.registerNames(&dxf.File{Sections: []*dxf.Section{{Name: "TABLES", Records: layers}}})
	for _, h := range []uint64{10, 12} {
		line := &dwg.Object{Type: 0x13, Handle: h + 20, IsEntity: true, Ent: &dwg.EntityCommon{Layer: dwg.Ref{Code: 5, H: h}}, Body: &dwg.Line{}}
		rec := toRecord(line)
		if n, _ := rec.Value(8); n != x.names[h] || y.importRecord(rec, true).Ent.Layer.H != h {
			t.Fatalf("reference to layer %X changed", h)
		}
	}
	dup := layers[2]
	if v := y.importRecord(dup, false).Body.(*dwg.Layer).Name; v != "0" {
		t.Fatalf("native layer name %q", v)
	}
	for i := range dup.Groups {
		if dup.Groups[i].Code == 2 {
			dup.Groups[i].Value = "Edited"
		}
	}
	if v := y.importRecord(dup, false).Body.(*dwg.Layer).Name; v != "Edited" {
		t.Fatalf("ignored edited layer name %q", v)
	}
}

func TestViewportIDsFollowLayoutBlockOrder(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Handle: 10, Type: 0x31, Body: &dwg.BlockHeader{Layout: dwg.Ref{H: 40}, Entities: []dwg.Ref{{H: 30}, {H: 17}, {H: 15}, {H: 25}}}})
	d.Add(&dwg.Object{Handle: 11, Type: 0x31, Body: &dwg.BlockHeader{Layout: dwg.Ref{H: 41}, Entities: []dwg.Ref{{H: 20}}}})
	d.Add(&dwg.Object{Handle: 12, Type: 0x31, Body: &dwg.BlockHeader{Layout: dwg.Ref{H: 42}, Entities: []dwg.Ref{{H: 21}}}})
	d.Add(&dwg.Object{Handle: 40, Type: 0x52, Body: &dwg.Layout{LastViewport: dwg.Ref{H: 15}}})
	d.Add(&dwg.Object{Handle: 41, Type: 0x52, Body: &dwg.Layout{LastViewport: dwg.Ref{H: 20}}})
	d.Add(&dwg.Object{Handle: 42, Type: 0x52, Body: &dwg.Layout{}})
	d.Add(&dwg.Object{Handle: 17, Type: 0x13, Body: &dwg.Line{}})
	for _, h := range []uint64{15, 20, 21, 25, 30} {
		view := &dwg.ViewportEnt{}
		if h == 25 {
			view.StatusFlags = 0x20000 // switched off
		}
		d.Add(&dwg.Object{Handle: h, Type: 0x22, IsEntity: true, Ent: &dwg.EntityCommon{EntMode: 1}, Body: view})
	}
	x := newCtx(d)
	for _, tc := range []struct {
		handle     uint64
		id, status string
	}{{30, "1", "2"}, {15, "2", "1"}, {25, "-1", ""}, {20, "1", "1"}, {21, "-1", ""}} {
		r := fidelityRecord(t, x, d.ByHandle[tc.handle])
		id, _ := r.Value(69)
		status, _ := r.Value(68)
		if strings.TrimSpace(id) != tc.id || strings.TrimSpace(status) != tc.status {
			t.Errorf("viewport %X: id/status %s/%s, want %s/%s", tc.handle, id, status, tc.id, tc.status)
		}
	}
}

func TestLayoutViewportListTracksBlockEdits(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	header := &dwg.BlockHeader{Entities: []dwg.Ref{{H: 20}, {H: 21}, {H: 22}}}
	d.Add(&dwg.Object{Handle: 10, Type: 0x31, Body: header})
	d.Add(&dwg.Object{Handle: 20, Type: 0x22})
	d.Add(&dwg.Object{Handle: 21, Type: 0x13})
	d.Add(&dwg.Object{Handle: 22, Type: 0x22})
	x := newCtx(d)
	ports := []dwg.Ref{{Code: 4, H: 20}, {Code: 4, H: 22}}
	for _, expected := range [][]dwg.Ref{ports, {ports[1], ports[0]}, nil} {
		layout := &dwg.Layout{BlockRecord: dwg.Ref{Code: 4, H: 10}, Viewports: expected}
		o := &dwg.Object{Type: 0x52, Handle: 15, Body: layout}
		var data bytes.Buffer
		w := dxf.NewWriter(&data)
		x.exportRecord(w, o)
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(data.String(), layoutViewportsGroup) == slices.Equal(expected, ports) {
			t.Fatal("unexpected viewport metadata")
		}
		g := parseGroups(data.String())
		r := &dxf.Record{Type: "LAYOUT", Groups: g[1:]}
		if got := x.importRecord(r, false).Body.(*dwg.Layout).Viewports; !slices.Equal(got, expected) {
			t.Fatalf("viewport list %v, want %v", got, expected)
		}
		entities := header.Entities
		header.Entities = entities[:1]
		got := x.importRecord(r, false).Body.(*dwg.Layout).Viewports
		header.Entities = entities
		if !slices.Equal(got, ports[:1]) {
			t.Fatalf("stale viewport metadata superseded an edit: %v", got)
		}
	}
}

func TestExtensionDictionaryCannotPointToDrawingEntity(t *testing.T) {
	d := dwg.NewDocument("AC1027", 30)
	d.Add(&dwg.Object{Handle: 7, Type: 0x13, IsEntity: true, Body: &dwg.Line{}, Ent: &dwg.EntityCommon{}})
	x := newCtx(d)
	o := &dwg.Object{Type: 0x31, Handle: 20, XDic: dwg.Ref{Code: 3, H: 7}, Body: &dwg.BlockHeader{}}
	var data bytes.Buffer
	w := dxf.NewWriter(&data)
	x.exportRecord(w, o)
	x.exportRecord(w, d.ByHandle[7])
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data.String(), "ACAD_XDICTIONARY") || !strings.Contains(data.String(), "LINE") {
		t.Fatal("invalid dictionary pointer or missing target line")
	}
}

func TestShapeFileDoesNotReplaceTheTextStyleWithTheSameName(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	x := newCtx(d)
	f := &dxf.File{Sections: []*dxf.Section{{Name: "TABLES", Records: []*dxf.Record{
		{Type: "TABLE", Groups: []dxf.Group{{Code: 2, Value: "STYLE"}}},
		{Type: "STYLE", Groups: []dxf.Group{{Code: 5, Value: "A"}, {Code: 2, Value: "Standard"}, {Code: 70, Value: "0"}}},
		{Type: "STYLE", Groups: []dxf.Group{{Code: 5, Value: "B"}, {Code: 2, Value: "STANDARD"}, {Code: 70, Value: "1"}}},
	}}}}
	x.registerNames(f)
	if x.byName["STYLE"]["STANDARD"] != 10 {
		t.Fatal("shape-file style displaced the text style on import")
	}
	text := &dwg.Object{Type: 0x35, Handle: 10, Body: &dwg.Style{TableEntry: dwg.TableEntry{Name: "Standard"}}}
	shape := &dwg.Object{Type: 0x35, Handle: 11, Body: &dwg.Style{TableEntry: dwg.TableEntry{Name: "STANDARD"}, IsShapeFile: true, FontName: "symbols.shx"}}
	d.Add(text)
	d.Add(shape)
	x = newCtx(d)
	if x.byName["STYLE"]["STANDARD"] != 10 {
		t.Fatal("shape-file style displaced the text style on export")
	}
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	x.exportRecord(w, shape)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	g := parseGroups(out.String())
	record := &dxf.Record{Type: "STYLE", Groups: g[1:]}
	if name, _ := record.Value(2); name != "" {
		t.Fatalf("shape file exported as text style %q", name)
	}
	back := x.importRecord(record, false).Body.(*dwg.Style)
	if back.Name != "STANDARD" || back.FontName != "symbols.shx" || !back.IsShapeFile {
		t.Fatalf("shape file changed: %+v", back)
	}
}

func TestStandardTextStyleInDXF(t *testing.T) {
	for _, tc := range []struct {
		name     string
		entries  []dwg.Ref
		explicit bool
	}{
		{"default record", []dwg.Ref{{H: 10}, {H: 11}}, false},
		{"separate record", []dwg.Ref{{H: 11}, {H: 10}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := dwg.NewDocument("AC1032", 30)
			d.Add(&dwg.Object{Type: 0x34, Handle: 1, Body: &dwg.TableControl{Entries: tc.entries}})
			d.Add(&dwg.Object{Type: 0x35, Handle: 10, Body: &dwg.Style{TableEntry: dwg.TableEntry{Name: "Standard"}}})
			d.Add(&dwg.Object{Type: 0x35, Handle: 11, Body: &dwg.Style{TableEntry: dwg.TableEntry{Name: "Notes"}}})
			x := newCtx(d)
			for _, body := range []dwg.Body{&dwg.Text{}, &dwg.MText{}, &dwg.Attrib{}, &dwg.Attdef{}} {
				*entityTextStyle(body) = dwg.Ref{Code: 5, H: 10}
				o := &dwg.Object{Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: body}
				r := fidelityRecord(t, x, o)
				if name, ok := r.Value(7); ok != tc.explicit || (ok && name != "Standard") {
					t.Errorf("%s exported text style %q, want explicit=%t", r.Type, name, tc.explicit)
				}
				// Older DXFs from this writer omit group 7 for Standard.
				r.Groups = slices.DeleteFunc(r.Groups, func(g dxf.Group) bool { return g.Code == 7 })
				if got := entityTextStyle(x.importRecord(r, true).Body).H; got != 10 {
					t.Errorf("%s with omitted style resolved to handle %X", r.Type, got)
				}
			}
		})
	}
}

func TestNullTextStyleCanBeEditedInDXF(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Type: 0x35, Handle: 10, Body: &dwg.Style{TableEntry: dwg.TableEntry{Name: "Standard"}}})
	x := newCtx(d)
	o := &dwg.Object{Type: 1, Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: &dwg.Text{}}
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	x.exportRecord(w, o)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	g := parseGroups(out.String())
	r := &dxf.Record{Type: "TEXT", Groups: g[1:]}
	if s := x.importRecord(r, true).Body.(*dwg.Text).Style; s.H != 0 {
		t.Fatal("null text style became Standard")
	}
	for i, group := range r.Groups {
		if group == (dxf.Group{Code: 1, Value: ""}) {
			r.Groups = slices.Insert(r.Groups, i+1, dxf.Group{Code: 7, Value: "Standard"})
			break
		}
	}
	if s := x.importRecord(r, true).Body.(*dwg.Text).Style; s.H != 10 {
		t.Fatal("explicitly assigned text style was overridden")
	}
}

func TestCachedGraphicsStayInTheirEntitySubclass(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	graphic := bytes.Repeat([]byte{2, 4, 6}, 110)
	o := &dwg.Object{Type: 0x13, Handle: 0x72, IsEntity: true, Ent: &dwg.EntityCommon{HasGraphic: true, Graphic: graphic}, Body: &dwg.Line{}}
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	x.exportRecord(w, o)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	g := parseGroups(out.String())
	r := &dxf.Record{Type: "LINE", Groups: g[1:]}
	b := x.importRecord(r, true)
	if b == nil || x.importErr != nil || !b.Ent.HasGraphic || !bytes.Equal(b.Ent.Graphic, graphic) {
		t.Fatal("cached entity graphics changed")
	}
}

func TestEditableHatchAndTextMaskSettings(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	h := &dwg.Hatch{Name: "SOLID", SolidFill: true, Associative: true, GradName: "LINEAR",
		GradColors: []dwg.HatchGradColor{{Value: 0, RGB: eRGB(0xc2, 0x00ff00)}, {Value: 1, RGB: eRGB(0xc2, 0xff0000)}}}
	tm := &dwg.MText{BgFlags: 0x10, BgColor: dCmcFromACI(256), BgScale: 1.25}
	for _, o := range []*dwg.Object{{Type: 0x4e, Body: h}, {Type: 0x2c, Body: tm}} {
		o.IsEntity, o.Handle, o.Ent = true, 0xb, &dwg.EntityCommon{}
		var out bytes.Buffer
		w := dxf.NewWriter(&out)
		x.exportRecord(w, o)
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		g := parseGroups(out.String())
		r := x.importRecord(&dxf.Record{Type: g[0].Value, Groups: g[1:]}, true)
		switch b := r.Body.(type) {
		case *dwg.Hatch:
			if b.IsGradient != 0 || !b.Associative || b.GradName != h.GradName || !slices.Equal(b.GradColors, h.GradColors) {
				t.Fatal("inactive gradient settings or associativity changed")
			}
		case *dwg.MText:
			if b.BgFlags != tm.BgFlags || b.BgColor.RGB != tm.BgColor.RGB || b.BgScale != tm.BgScale {
				t.Fatal("text frame color or margin changed")
			}
		}
	}
}

func TestUnjustifiedAttributeKeepsItsStoredAlignmentPoint(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	x := &ctx{d: d}
	r := &dxf.Record{Type: "ATTDEF", Groups: []dxf.Group{
		{Code: 5, Value: "15"}, {Code: 100, Value: "AcDbText"}, {Code: 10, Value: "3"}, {Code: 20, Value: "1"},
		{Code: 100, Value: "AcDbAttributeDefinition"}, {Code: 2, Value: "TAG"},
		{Code: 11, Value: "3"}, {Code: 21, Value: "1"}, {Code: 31, Value: "0"},
	}}
	obj := x.importRecord(r, true)
	a := obj.Body.(*dwg.Attdef)
	if a.Alignment != [2]float64{3, 1} || a.DataFlags&2 != 0 {
		t.Fatalf("stored attribute alignment lost: %v, flags %X", a.Alignment, a.DataFlags)
	}
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	x.exportRecord(w, obj)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.ReplaceAll(out.String(), "\r", ""), "\n 11\n"); n != 1 {
		t.Fatalf("expected one alignment point in the attribute subclass, got %d", n)
	}
}

func TestAttributeAlignmentCoordinates(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	for _, tc := range []struct {
		name          string
		normal, world [3]float64
	}{
		{"mirrored", [3]float64{0, 0, -1}, [3]float64{-2, 3, -4}},
		{"tilted", [3]float64{0, 0.6, 0.8}, [3]float64{-2, 0, 5}},
		{"near pole", [3]float64{1, 0, 100}, [3]float64{204 / math.Sqrt(10001), 3, 398 / math.Sqrt(10001)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, typ := range []int{2, 3} {
				a := dwg.AttribCommon{TextCommon: dwg.TextCommon{Insertion: [2]float64{1, 3}, Alignment: [2]float64{2, 3}, HAlign: 1, Height: 1, WidthFact: 1, Elevation: 4, Extrusion: tc.normal}}
				obj := &dwg.Object{Handle: 11, Type: typ, IsEntity: true, Ent: &dwg.EntityCommon{}}
				tail := "AcDbAttribute"
				obj.Body = &dwg.Attrib{AttribCommon: a}
				if typ == 3 {
					tail, obj.Body = "AcDbAttributeDefinition", &dwg.Attdef{AttribCommon: a}
				}
				rec := fidelityRecord(t, x, obj)
				reader := dxf.NewReadMapper(rec)
				for _, part := range []struct {
					name string
					want [3]float64
				}{{"AcDbText", [3]float64{2, 3, 4}}, {tail, tc.world}} {
					reader.Subclass(part.name)
					if !reader.Has(11) {
						t.Fatalf("%s has no alignment", part.name)
					}
					var got [3]float64
					reader.Point3(11, &got)
					for i, v := range got {
						if math.Abs(v-part.want[i]) > 1e-12 {
							t.Fatalf("%s point %v, want %v", part.name, got, part.want)
						}
					}
				}
				read := func(r *dxf.Record) [2]float64 {
					o := x.importRecord(r, true)
					if typ == 3 {
						return o.Body.(*dwg.Attdef).Alignment
					}
					return o.Body.(*dwg.Attrib).Alignment
				}
				if got := read(rec); got != a.Alignment {
					t.Fatalf("changed stored alignment %v", got)
				}
				at := slices.IndexFunc(rec.Groups, func(g dxf.Group) bool { return g.Code == 11 })
				// Earlier exports duplicated the plane coordinates in both subclasses.
				previous := *rec
				previous.Groups = slices.Clone(rec.Groups)
				copy(previous.Groups[reader.Pos()-3:reader.Pos()], rec.Groups[at:at+3])
				if got := read(&previous); got != a.Alignment {
					t.Fatalf("legacy duplicate alignment %v", got)
				}
				// Third-party DXFs can supply just the trailing world-space point.
				rec.Groups = slices.Delete(rec.Groups, at, at+3)
				if got := read(rec); math.Hypot(got[0]-2, got[1]-3) > 1e-12 {
					t.Fatalf("world-only alignment %v", got)
				}
			}
		})
	}
}

func TestExternalSymbolTableReferences(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	for i, name := range []string{"Plant", "Plant|Unit", "Local"} {
		d.Add(&dwg.Object{Type: 0x31, Handle: uint64(i + 10), Body: &dwg.BlockHeader{
			TableEntry: dwg.TableEntry{Name: name}, IsXref: i == 0, XrefOverlaid: i == 1}})
	}
	x := newCtx(d)
	for _, tc := range []struct {
		name      string
		dependent bool
		want      uint64
	}{{"plant|pipes", true, 10}, {"Plant|UNIT|labels", true, 11},
		{"Plant|detail|labels", true, 10}, {"Local|text", true, 0}, {"Plant|pipes", false, 0}} {
		entry := dwg.TableEntry{Name: tc.name, Xdep: tc.dependent, XrefBlock: dwg.Ref{Code: 5}}
		x.restoreTableXref(&entry)
		if entry.XrefBlock != (dwg.Ref{Code: 5, H: tc.want}) {
			t.Errorf("%s with dependency %v: got %+v, want %X", tc.name, tc.dependent, entry.XrefBlock, tc.want)
		}
	}
}

func TestAnonymousBlockNamesAgreeWithTheirReferences(t *testing.T) {
	d := dwg.NewDocument("AC1018", 30)
	control := &dwg.TableControl{Special: []dwg.Ref{{H: 10}, {H: 11}}, Entries: []dwg.Ref{{H: 12}, {H: 13}}}
	d.Add(&dwg.Object{Type: 0x30, Handle: 1, Body: control})
	for i, name := range []string{"*Model_Space", "*Paper_Space", "*M5", "*M5"} {
		d.Add(&dwg.Object{Type: 0x31, Handle: uint64(10 + i), Owner: dwg.Ref{Code: 4, H: 1},
			Body: &dwg.BlockHeader{TableEntry: dwg.TableEntry{Name: name}, Anonymous: i >= 2}})
	}
	x := newCtx(d)
	for i, want := range []string{"*M0", "*M1"} {
		h := uint64(12 + i)
		o := d.ByHandle[h]
		var buf bytes.Buffer
		w := dxf.NewWriter(&buf)
		w.Str(0, "SECTION")
		w.Str(2, "TABLES")
		x.exportRecord(w, o)
		w.Str(0, "ENDSEC")
		w.Str(0, "EOF")
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		f, err := dxf.Parse(&buf)
		if err != nil {
			t.Fatal(err)
		}
		recordName, _ := f.Section("TABLES").Records[0].Value(2)
		if x.names[h] != want || recordName != want || x.byName["BLOCK_RECORD"][want] != h {
			t.Fatalf("handle %X: block record %q, reference name %q, want %q", h, recordName, x.names[h], want)
		}
	}
}

func TestMTextColumnAttachmentMatchesTheText(t *testing.T) {
	x := newCtx(dwg.NewDocument("AC1032", 30))
	b := &dwg.MText{Value: "First\\PSecond", TextHeight: 2, NotAnnotative: true, ColType: 2, ColCount: 1, ColHeights: []float64{-6}}
	o := &dwg.Object{Type: 0x2c, Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: b}
	for attach := int16(1); attach <= 9; attach++ {
		b.Attachment = attach
		r := fidelityRecord(t, x, o)
		i := slices.Index(r.Groups, dxf.Group{Code: 101, Value: "Embedded Object"})
		if i < 0 || i+1 >= len(r.Groups) || r.Groups[i+1].Code != 70 || r.Groups[i+1].Int() != int64(attach) {
			t.Fatalf("missing embedded attachment %d", attach)
		}
		// Older DXFs can have a constant 1 here. Keep the main MTEXT attachment on import.
		r.Groups[i+1].Value = "1"
		got := x.importRecord(r, true).Body.(*dwg.MText)
		if got.Attachment != attach || got.AAttachment != int32(attach) {
			t.Fatalf("lost main attachment %d on import", attach)
		}
	}
}

func TestMTextEmbeddedCoordinatesStayInTheirOwnComponent(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	x := &ctx{d: d}
	rec := &dxf.Record{Type: "MTEXT", Groups: []dxf.Group{
		{Code: 5, Value: "12"}, {Code: 330, Value: "1"}, {Code: 100, Value: "AcDbEntity"}, {Code: 8, Value: "0"},
		{Code: 100, Value: "AcDbMText"}, {Code: 10, Value: "24"}, {Code: 20, Value: "10"},
		{Code: 40, Value: "2"}, {Code: 71, Value: "1"}, {Code: 72, Value: "5"}, {Code: 1, Value: "note"},
		{Code: 73, Value: "1"}, {Code: 44, Value: "1"},
		{Code: 101, Value: "Embedded Object"}, {Code: 70, Value: "1"},
		{Code: 10, Value: "1"}, {Code: 20, Value: "0"}, {Code: 30, Value: "0"},
		{Code: 11, Value: "24"}, {Code: 21, Value: "10"}, {Code: 31, Value: "0"},
		{Code: 40, Value: "12"}, {Code: 41, Value: "0"}, {Code: 42, Value: "10"}, {Code: 43, Value: "2"},
		{Code: 71, Value: "2"}, {Code: 72, Value: "1"}, {Code: 44, Value: "12"},
		{Code: 45, Value: "3"}, {Code: 73, Value: "0"}, {Code: 74, Value: "0"}, {Code: 46, Value: "-2"},
	}}
	b := x.importRecord(rec, true).Body.(*dwg.MText)
	if b.XAxis != [3]float64{1, 0, 0} || b.ColType != 2 || b.ColCount != 1 || b.LineSpStyle != 1 || b.LineSpFactor != 1 {
		t.Fatalf("incorrectly read MTEXT direction, spacing or column data: %+v", b)
	}
}

func TestMTextAnnotationStateSurvivesDXF(t *testing.T) {
	x := &ctx{d: dwg.NewDocument("AC1032", 30)}
	annotation := []dxf.Group{{Code: 1001, Value: "AcadAnnotative"}, {Code: 1000, Value: "AnnotativeData"},
		{Code: 1002, Value: "{"}, {Code: 1070, Value: "1"}, {Code: 1070, Value: "1"}, {Code: 1002, Value: "}"}}
	for _, tc := range []struct {
		name    string
		extra   []dxf.Group
		enabled bool
	}{
		{"plain", nil, false},
		{"standard annotation", annotation, true},
		{"native without xdata", []dxf.Group{{Code: 102, Value: mtextAnnotationGroup}, {Code: 290, Value: "1"}, {Code: 102, Value: "}"}}, true},
		{"native off despite xdata", append([]dxf.Group{{Code: 102, Value: mtextAnnotationGroup}, {Code: 290, Value: "0"}, {Code: 102, Value: "}"}}, annotation...), false},
	} {
		r := &dxf.Record{Type: "MTEXT", Groups: []dxf.Group{{Code: 5, Value: "21"}, {Code: 100, Value: "AcDbEntity"}, {Code: 100, Value: "AcDbMText"}, {Code: 1, Value: "label"}}}
		r.Groups = append(r.Groups, tc.extra...)
		if b := x.importRecord(r, true).Body.(*dwg.MText); b.NotAnnotative == tc.enabled {
			t.Errorf("%s: incorrect native annotation flag", tc.name)
		}
	}
}

func TestLegacyMTextUnicodeEscapeWithInlineFont(t *testing.T) {
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	w.UnescapeU = true
	text := strings.Repeat("A", 246) + `{\fArial|b0|i0|c0|p34;\U+00B0}C`
	mtextValue(dxf.NewWriteMapper(w), &text)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	groups := parseGroups(out.String())
	var got string
	mtextValue(dxf.NewReadMapper(&dxf.Record{Groups: groups}), &got)
	if len(groups) != 2 || got != text {
		t.Fatalf("explicit glyph changed across MTEXT chunks: %q", got)
	}
}

func TestSplineFitMethodWithStoredControlPoints(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	x := &ctx{d: d}
	r := &dxf.Record{Type: "SPLINE", Groups: []dxf.Group{
		{Code: 100, Value: "AcDbSpline"}, {Code: 70, Value: "1152"}, {Code: 71, Value: "1"},
		{Code: 72, Value: "4"}, {Code: 73, Value: "2"}, {Code: 74, Value: "0"},
		{Code: 40, Value: "0"}, {Code: 40, Value: "0"}, {Code: 40, Value: "1"}, {Code: 40, Value: "1"},
		{Code: 10, Value: "1"}, {Code: 20, Value: "2"}, {Code: 30, Value: "0"},
		{Code: 10, Value: "3"}, {Code: 20, Value: "4"}, {Code: 30, Value: "0"},
	}}
	b := &dwg.Spline{}
	splineFields(dxf.NewReadMapper(r), x, nil, b)
	if b.FitLayout(true) || b.KnotParam != 2 || b.Flags1&1 == 0 || len(b.Knots) != 4 ||
		!slices.Equal(b.CtrlPts, [][3]float64{{1, 2, 0}, {3, 4, 0}}) {
		t.Fatalf("fit editing mode discarded its stored control polygon: %+v", b)
	}
}

func TestProxyObjectWithEmbeddedStreams(t *testing.T) {
	for _, version := range []string{"AC1018", "AC1021", "AC1027", "AC1032"} {
		d := dwg.NewDocument(version, 30)
		x := &ctx{d: d, outVersion: version}
		body := &dwg.ProxyObject{ClassID: 750, ClassName: "cn:CustomStyle", DrawingFormat: 25 | 104<<16, Version: 25, MaintVersion: 104,
			OrigDataFormat: true, Data: []byte{0xa0}, DataBits: 3, Strings: []byte{0xc0}, StringBits: 2,
			ObjIDs: []dwg.Ref{{Code: 5, H: 9}}}
		obj := &dwg.Object{Type: 499, Handle: 5, Owner: dwg.Ref{Code: 4, H: 1}, XDicMiss: true, Body: body}
		if !d.Version.R2007 {
			body.Strings, body.StringBits = nil, 0
		}
		decoded := d.DecodeNativeRecord(obj.Encode(d.Version, d.Text), obj.Handle)
		if decoded == nil || decoded.Body.(*dwg.ProxyObject).ClassName != body.ClassName {
			t.Fatalf("%s: native proxy class name was not decoded", version)
		}
		var out bytes.Buffer
		w := dxf.NewWriter(&out)
		w.Str(0, "SECTION")
		w.Str(2, "OBJECTS")
		x.exportRecord(w, obj)
		w.Str(0, "ENDSEC")
		w.Str(0, "EOF")
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		f, err := dxf.Parse(&out)
		if err != nil {
			t.Fatal(err)
		}
		back := x.importRecord(f.Section("OBJECTS").Records[0], false)
		if back == nil || back.Type != 499 || x.importErr != nil {
			t.Fatalf("%s: genuine proxy not restored: %v", version, x.importErr)
		}
		b := back.Body.(*dwg.ProxyObject)
		if b.ClassID != 750 || b.ClassName != body.ClassName || !b.OrigDataFormat || b.DataBits != 3 || !bytes.Equal(b.Data, body.Data) ||
			b.StringBits != body.StringBits || !bytes.Equal(b.Strings, body.Strings) || !slices.Equal(b.ObjIDs, body.ObjIDs) ||
			(d.Version.R2018 && (b.Version != 25 || b.MaintVersion != 104)) ||
			(!d.Version.R2018 && b.DrawingFormat != body.DrawingFormat) {
			t.Fatalf("%s: proxy payload changed: %+v", version, b)
		}
	}
}

func TestDetachedRecordsKeepTheirMissingOwner(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.File = &container.File{Version: "AC1032"}
	x := &ctx{d: d, hdr: &dwg.Header{}, outVersion: "AC1032"}
	x.hdr.Vars.DictNamedObjects.H = 1
	d.Add(&dwg.Object{Type: 0x2a, Handle: 1, Body: &dwg.Dictionary{}})
	for _, o := range []*dwg.Object{
		{Type: 0x2a, Handle: 7, Owner: dwg.Ref{Code: 4, H: 55}, XDicMiss: true,
			Body: &dwg.Dictionary{Names: []string{"setting"}, Items: []dwg.Ref{{Code: 2, H: 8}}}},
		{Type: 0x4f, Handle: 8, Owner: dwg.Ref{Code: 4, H: 7}, XDicMiss: true, Body: &dwg.XRecord{Cloning: 1}},
	} {
		o.Raw = o.Encode(d.Version, d.Text)
		d.Add(o)
	}
	x.prepareDXFObjects()
	if len(eDict(x.d.ByHandle[1]).Names) != 2 || len(eDict(d.ByHandle[1]).Names) != 0 {
		t.Fatal("detached records should be carried only in the exported dictionary")
	}
	x.restoreNativeRecords()
	if x.d.ByHandle[7].Type != 0x2a || x.d.ByHandle[7].Owner.H != 55 || x.d.ByHandle[8].Owner.H != 7 ||
		len(eDict(x.d.ByHandle[1]).Names) != 0 {
		t.Fatal("detached dictionary and its child lost their original ownership")
	}
}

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

func TestStoredBlockAttributeFlag(t *testing.T) {
	b := &dwg.BlockHeader{HasAttribs: true, Loaded: true}
	if got := blockFlags(b); got != 2|32 {
		t.Fatalf("linework-only block flags: %d", got)
	}
	b.HasAttribs = false
	if got := blockFlags(b); got != 32 {
		t.Fatalf("disabled block attribute flag: %d", got)
	}
}

func TestModelerDisplayRoundTripAndDXFEdits(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.File = &container.File{Version: "AC1032"}
	geometry := []byte("test SAB")
	x := &ctx{d: d, outVersion: "AC1032", asm: map[uint64][]byte{42: geometry}}
	a := &dwg.Acis{Version: 2, Data: dwg.AcisData{File: geometry}, HasRevision: true,
		GUID: [16]byte{0x41, 0x22, 0x33, 0x44, 0xff, 0, 0, 1, 8},
		AcisDisplay: dwg.AcisDisplay{Wireframe: true, PointPresent: true, Point: [3]float64{12.5, 9, 0},
			NumIsolines: 4, IsolinesPresent: true, Empty2: true,
			Materials: []dwg.ModelerReference{{Low: 2, Handle: dwg.Ref{Code: 5, H: 13}}}}}
	obj := &dwg.Object{Handle: 42, Type: 0x25, IsEntity: true, XDicMiss: true,
		Ent: &dwg.EntityCommon{EntMode: 2, LtypeScale: 1}, Body: a}
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	x.exportRecord(w, obj)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	groups := parseGroups(out.String())
	r := &dxf.Record{Type: "REGION", Groups: groups[1:]}
	read := func() *dwg.Acis { return x.importRecord(r, true).Body.(*dwg.Acis) }
	got := read()
	if !got.HasRevision || got.GUID != a.GUID || got.Point != a.Point || !got.Wireframe ||
		!slices.Equal(got.Materials, a.Materials) || !bytes.Equal(got.Data.File, geometry) {
		t.Fatalf("modeler data changed: %+v", got)
	}
	// Editing standard fields must take precedence over the extra display data.
	for i, g := range r.Groups {
		if g.Code == 2 && g.Value == formatGUID(a.GUID) {
			r.Groups[i].Value = "{00000001-0002-0003-0405-060708090a0b}"
		}
		if g.Code == 290 {
			r.Groups[i].Value = "0"
		}
	}
	if got = read(); got.GUID == a.GUID || got.HasRevision || got.Point != a.Point {
		t.Fatal("the display cache replaced edited DXF revision fields")
	}
	x.asm[42] = []byte("edited SAB")
	if got = read(); got.Wireframe || len(got.Materials) != 0 || !bytes.Equal(got.Data.File, x.asm[42]) {
		t.Fatal("stale wireframe or materials after an edit to the solid")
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
	x.restoreNativeRecords()
	if carrier.Type != 0x4F {
		t.Fatal("restored a control into another version")
	}
	x.outVersion = "AC1032"
	x.restoreNativeRecords()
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
