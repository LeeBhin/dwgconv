package conv

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

const nullTextStyleGroup = "{DWGCONV_NULL_TEXT_STYLE"
const duplicateLayerGroup = "{DWGCONV_LAYER_NAME"
const defpointsPlotGroup = "{DWGCONV_DEFPOINTS_PLOT"
const duplicateStyleGroup = "{DWGCONV_STYLE_NAME"
const dimStyleNameGroup = "{DWGCONV_DIMSTYLE_NAME"
const appIDNameGroup = "{DWGCONV_APPID_NAME"
const shapeTextStyleGroup = "{DWGCONV_TEXT_SHAPE_STYLE"
const shapeStyleXrefGroup = "{DWGCONV_SHAPE_STYLE_XREF"
const duplicateBlockGroup = "{DWGCONV_BLOCK_NAME"
const noDataStoreFlagGroup = "{DWGCONV_NO_ACDS_FLAG"

func integerGroup(groups []dxf.Group, marker string, codes ...int) []int64 {
	i := slices.Index(groups, dxf.Group{Code: 102, Value: marker})
	end := i + 1 + len(codes)
	if i < 0 || end >= len(groups) || groups[end] != (dxf.Group{Code: 102, Value: "}"}) {
		return nil
	}
	values := make([]int64, len(codes))
	for j, code := range codes {
		g := groups[i+1+j]
		v, err := strconv.ParseInt(strings.TrimSpace(g.Value), 10, 32)
		if g.Code != code || err != nil {
			return nil
		}
		values[j] = v
	}
	return values
}

func storedSymbolName(r *dxf.Record, group, name string) string {
	i := slices.Index(r.Groups, dxf.Group{Code: 102, Value: group})
	if i >= 0 && i+3 < len(r.Groups) && r.Groups[i+1] == (dxf.Group{Code: 300, Value: name}) && r.Groups[i+2].Code == 301 && r.Groups[i+3] == (dxf.Group{Code: 102, Value: "}"}) {
		return r.Groups[i+2].Value
	}
	return name
}

func hasStoredData(o *dwg.Object) bool {
	if len(o.Thumbnail) > 0 {
		return true
	}
	b, ok := o.Body.(*dwg.Acis)
	return ok && !b.Empty && b.Version == 2 && len(b.Data.File) > 0
}

func entityTextStyle(body dwg.Body) *dwg.Ref {
	switch b := body.(type) {
	case *dwg.Text:
		return &b.Style
	case *dwg.Attrib:
		return &b.Style
	case *dwg.Attdef:
		return &b.Style
	case *dwg.MText:
		return &b.Style
	}
	return nil
}

type symbolTableRecord interface {
	SymbolTableEntry() *dwg.TableEntry
}

// exportRecord writes one entity or object record (0, 5, common groups, fields, xdata).
func (x *ctx) exportRecord(w *dxf.Writer, o *dwg.Object) bool {
	mp := mappingFor(o)
	if mp == nil {
		return false
	}
	name := mp.dxfName
	if mp.name != nil {
		name = mp.name(o)
	}
	w.Str(0, name)
	m := dxf.NewWriteMapper(w)
	if mp.preHandle != nil {
		mp.preHandle(m, x, o)
	}
	w.Handle(mp.handleCode, o.Handle)
	if b, ok := o.Body.(*dwg.Wipeout); ok && needsWipeoutClosure(&b.Image) {
		w.Str(102, wipeoutClosureGroup)
		w.Int(90, int64(len(b.ClipVerts)))
		w.Str(102, "}")
	}
	if h, ok := o.Body.(*dwg.Hatch); ok {
		writeInactiveGradient(w, x, o, h)
	}
	if x.d.Version.R2018 {
		var style *dwg.ModelDocViewStyle
		switch b := o.Body.(type) {
		case *dwg.SectionViewStyle:
			style = &b.ModelDocViewStyle
		case *dwg.DetailViewStyle:
			style = &b.ModelDocViewStyle
		}
		if style != nil && style.Description == "" {
			w.Str(102, viewStyleNameGroup)
			w.Str(300, viewStyleDisplayName(x, o))
			w.Str(301, "")
			w.Str(102, "}")
		}
	}
	var nativeName, group string
	switch b := o.Body.(type) {
	case *dwg.Style:
		if !b.IsShapeFile {
			nativeName, group = b.Name, duplicateStyleGroup
		} else if b.XrefBlock.H != 0 {
			// A shape-file STYLE has no public DXF name from which to
			// recover its native table reference.
			w.Str(102, shapeStyleXrefGroup)
			w.Handle(340, b.XrefBlock.H)
			w.Str(102, "}")
		}
	case *dwg.Layer:
		nativeName, group = b.Name, duplicateLayerGroup
		if b.Flags&16 != 0 && strings.EqualFold(x.names[o.Handle], "Defpoints") {
			w.Str(102, defpointsPlotGroup)
			w.Str(102, "}")
		}
	case *dwg.DimStyle:
		nativeName, group = b.Name, dimStyleNameGroup
	case *dwg.AppID:
		nativeName, group = b.Name, appIDNameGroup
	case *dwg.BlockHeader:
		if !strings.HasPrefix(b.Name, "*") {
			nativeName, group = b.Name, duplicateBlockGroup
		}
	}
	if alias, ok := x.names[o.Handle]; group != "" && ok && alias != nativeName {
		w.Str(102, group)
		w.Str(300, alias)
		w.Str(301, nativeName)
		w.Str(102, "}")
	}
	if x.d.Version.R2013 && !o.HasDS && hasStoredData(o) {
		w.Str(102, noDataStoreFlagGroup)
		w.Str(102, "}")
	}
	if layout, ok := o.Body.(*dwg.Layout); ok {
		x.exportLayoutViewports(w, layout)
	}
	if b, ok := o.Body.(*dwg.Acis); ok && x.d.Version.R2013 && b.Version == 2 {
		x.exportModelerDisplay(w, o, b)
	}
	if b, ok := o.Body.(*dwg.Table); ok && x.d.Version.R2010 && x.d.File != nil {
		x.exportTableContent(w, o, b)
	}
	if b, ok := o.Body.(*dwg.Spline); ok {
		writeSplineForm(w, b, x.d.Version.R2013)
	}
	if b, ok := o.Body.(*dwg.Ole2Frame); ok && b.Mode != 0 {
		w.Str(102, oleModeGroup)
		w.Int(90, int64(b.Mode))
		w.Str(102, "}")
	}
	if !o.IsEntity && x.hdr != nil && x.d.File != nil && o.Handle == x.hdr.Vars.DictNamedObjects.H {
		x.exportFileDependencies(w)
	}
	if style := entityTextStyle(o.Body); style != nil {
		if style.H == 0 {
			// An absent DXF group 7 normally resolves to Standard.
			w.Str(102, nullTextStyleGroup)
			w.Str(102, "}")
		} else if record := x.d.ByHandle[style.H]; record != nil {
			// A shape-file style has no DXF text style name. Some DWGs still use
			// it for text, even alongside a regular style of the same name.
			if shape, ok := record.Body.(*dwg.Style); ok && shape.IsShapeFile {
				w.Str(102, shapeTextStyleGroup)
				w.Str(300, shape.Name)
				w.Handle(340, style.H)
				w.Str(102, "}")
			}
		}
	}
	if b, ok := o.Body.(*dwg.MText); ok && x.d.Version.R2018 && !b.NotAnnotative != x.mtextAnnotativeXData(o) {
		// Some original DWGs have a native annotation flag that differs from their xdata.
		w.Str(102, mtextAnnotationGroup)
		w.Int(290, int64(b2i(!b.NotAnnotative)))
		w.Str(102, "}")
	}
	if proxy, ok := o.Body.(*dwg.ProxyObject); ok {
		// A fixed proxy can describe the same class and drawing version as a
		// class instance exported as a proxy. Keep its physical DWG type.
		w.Str(102, nativeProxyGroup)
		if proxy.ClassName != "" {
			w.Str(1, proxy.ClassName)
		}
		w.Str(102, "}")
	}
	if shape, ok := o.Body.(*dwg.Shape); ok {
		// DXF 2 names a glyph in an external shape file. A stream-only
		// conversion can still preserve its DWG index and STYLE reference.
		w.Str(102, "{DWGCONV_SHAPE")
		w.Int(70, int64(shape.ShapeNo))
		w.Handle(340, shape.ShapeFile.H)
		w.Str(102, "}")
	}
	if proxy, ok := o.Body.(*dwg.ProxyEntity); ok {
		if !x.d.Version.R2007 && !proxy.OrigDXF && proxy.DrawingFmt&0xffff >= 27 && !proxy.HasProxyStringFrame() {
			w.Str(102, unframedProxyGroup)
			w.Str(102, "}")
		}
		w.Str(102, nativeProxyEntityGroup)
		if proxy.ClassName != "" {
			w.Str(1, proxy.ClassName)
		}
		w.Str(102, "}")
	}
	if o.IsEntity {
		x.entityCommon(m, o)
	} else {
		owner := o.Owner.H
		x.ownership(m, o, &owner)
	}
	mp.fields(m, x, o, o.Body)
	x.xdata(m, o)
	return true
}

func (x *ctx) restoreTextStyle(r *dxf.Record, style *dwg.Ref) {
	name, explicit := r.Value(7)
	if !explicit {
		if slices.Contains(r.Groups, dxf.Group{Code: 102, Value: nullTextStyleGroup}) {
			*style = dwg.Ref{Code: 5}
		}
		return
	}
	i := slices.Index(r.Groups, dxf.Group{Code: 102, Value: shapeTextStyleGroup})
	if i < 0 || i+3 >= len(r.Groups) || r.Groups[i+1] != (dxf.Group{Code: 300, Value: name}) ||
		r.Groups[i+2].Code != 340 || r.Groups[i+3] != (dxf.Group{Code: 102, Value: "}"}) {
		return
	}
	h := r.Groups[i+2].Handle()
	if record := x.d.ByHandle[h]; record != nil {
		if shape, ok := record.Body.(*dwg.Style); ok && shape.IsShapeFile && shape.Name == name {
			*style = dwg.Ref{Code: 5, H: h}
		}
	}
}

// importRecord builds an object from a DXF record using the registered mapping for its type.
func (x *ctx) importRecord(r *dxf.Record, entity bool) *dwg.Object {
	mps := byDXFName[r.Type]
	if len(mps) == 0 {
		return nil
	}
	mp := mps[0]
	for _, c := range mps { // prefer the fixed-type mapping when one exists
		if c.dwgType != 0 && c.match == nil {
			mp = c
			break
		}
	}
	for _, c := range mps {
		if c.match != nil && c.match(r) {
			mp = c
			break
		}
	}
	if mp.match != nil && !mp.match(r) || mp.accept != nil && !mp.accept(x, r) {
		return nil // e.g. a proxy whose data is in another DWG version: cannot be restored
	}
	o := &dwg.Object{Handle: r.Handle(mp.handleCode), IsEntity: entity, Body: mp.newBody(), Type: mp.dwgType}
	m := dxf.NewReadMapper(r)
	if mp.preHandle != nil {
		mp.preHandle(m, x, o)
	}
	var h uint64
	m.Handle(mp.handleCode, &h)
	if entity {
		o.Ent = &dwg.EntityCommon{}
		x.entityCommon(m, o)
		fixNullRefs(reflect.ValueOf(o.Ent)) // e.g. plot style flags 3 with a null handle (390 = 0) — code 0 is rejected
	} else {
		owner := uint64(0)
		x.ownership(m, o, &owner)
		o.Owner = dwg.Ref{Code: 4, H: owner}
	}
	mp.fields(m, x, o, o.Body)
	if b, ok := o.Body.(*dwg.Table); ok && x.d.Version.R2010 {
		x.restoreTableContent(r, o, b)
	}
	x.xdata(m, o)
	if style := entityTextStyle(o.Body); style != nil {
		x.restoreTextStyle(r, style)
	}
	if leader, ok := o.Body.(*dwg.Leader); ok {
		if v, _ := r.Value(75); strings.TrimSpace(v) == "1" {
			x.removeDerivedLeaderKnee(o, leader)
		}
	}

	// table records written by AutoCAD carry the "referenced" bit (64); DXF does not, so set it
	if record, ok := o.Body.(symbolTableRecord); ok {
		record.SymbolTableEntry().Flag64 = true
	}
	if x.d.Version.R2013 {
		o.Thumbnail = x.thumbnails[o.Handle]
		o.HasDS = hasStoredData(o) && !slices.Contains(r.Groups, dxf.Group{Code: 102, Value: noDataStoreFlagGroup})
	}
	fixNullRefs(reflect.ValueOf(o.Body))
	if _, ok := o.Body.(*dwg.BlockHeader); ok {
		if n, ok := entryName(o); ok {
			setNameField(o, dwgBlockName(n)) // "*D12" is stored as "*D" in DWG
		}
	}
	return o
}

// fixNullRefs gives null handle references a pointer code: AutoCAD never writes code 0 for a
// handle field, and readers reject it ("object improperly read"). The code is the field's
// `ref:"N"` tag (AutoCAD checks it, e.g. VPORT background 4 / sun 3), otherwise 5.
func fixNullRefs(v reflect.Value) { fixNullRefsCode(v, 5) }

func fixNullRefsCode(v reflect.Value, code byte) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			fixNullRefsCode(v.Elem(), code)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(dwg.Ref{}) {
			if r := v.Interface().(dwg.Ref); r.H == 0 && r.Code == 0 && v.CanSet() {
				v.Set(reflect.ValueOf(dwg.Ref{Code: code}))
			}
			return
		}
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if f.IsExported() || f.Anonymous {
				c := byte(5)
				if t := f.Tag.Get("ref"); t != "" {
					c = t[0] - '0'
				}
				fixNullRefsCode(v.Field(i), c)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			fixNullRefsCode(v.Index(i), code)
		}
	}
}
