package conv

import (
	"fmt"
	"slices"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

const nativeProxyGroup = "{DWGCONV_PROXY_OBJECT"
const nativeProxyEntityGroup = "{DWGCONV_PROXY_ENTITY"
const unframedProxyGroup = "{DWGCONV_UNFRAMED_PROXY"

func groupString(groups []dxf.Group, marker string) string {
	i := slices.Index(groups, dxf.Group{Code: 102, Value: marker})
	if i >= 0 && i+1 < len(groups) && groups[i+1].Code == 1 {
		return groups[i+1].Value
	}
	return ""
}

// Objects of classes whose layout is not decoded (RawBody) are written as ACAD_PROXY_OBJECT /
// ACAD_PROXY_ENTITY carrying their original bits, as ODA writes them. On import, a proxy whose
// data is in the output format (71 = AC1032) and whose class is in the CLASSES section is
// restored as the original object.

// proxyHandleGroup maps a handle reference code to its DXF group (§2.13).
func proxyHandleGroup(code byte) int {
	switch code {
	case 2:
		return 350
	case 3:
		return 360
	case 5:
		return 340
	}
	return 330
}

func proxyHandleCode(group int) byte {
	switch group {
	case 350:
		return 2
	case 360:
		return 3
	case 340:
		return 5
	}
	return 4
}

func init() {
	register("ACAD_PROXY_OBJECT", 499, func(m *dxf.Mapper, x *ctx, o *dwg.Object, b *dwg.ProxyObject) {
		if m.Reading() {
			b.ClassName = groupString(m.Record().Groups, nativeProxyGroup)
		}
		m.Subclass("AcDbProxyObject")
		id := int32(499)
		m.Int32(90, &id)
		m.Int32(91, &b.ClassID)
		ver, maint := b.Version, b.MaintVersion
		if !x.d.Version.R2018 {
			ver, maint = b.DrawingFormat&0xffff, int32(uint32(b.DrawingFormat)>>16)
		}
		m.Int32(71, &ver)
		m.Int32(97, &maint)
		if m.Reading() {
			if x.d.Version.R2018 {
				b.Version, b.MaintVersion = ver, maint
			} else {
				b.DrawingFormat = maint<<16 | ver&0xffff
			}
		}
		m.Bool(70, &b.OrigDataFormat)
		proxyPayload(m, x, &b.Data, &b.DataBits, &b.Strings, &b.StringBits, &b.ObjIDs)
	})
	mp := register("ACAD_PROXY_OBJECT", 0, func(m *dxf.Mapper, x *ctx, o *dwg.Object, b *dwg.RawBody) {
		sub, id := "AcDbProxyObject", int32(499)
		if o.IsEntity {
			sub, id = "AcDbProxyEntity", 498
		}
		m.Subclass(sub)
		m.Int32(90, &id)
		cls := int32(o.Type)
		m.Int32(91, &cls)
		ver, maint := int16(x.auxVersion), int32(x.auxMaint)
		m.Int16(71, &ver)
		m.Int32(97, &maint)
		var dxfFormat int16
		m.Int16(70, &dxfFormat)
		if m.Reading() {
			o.Type = int(cls)
		}
		if o.IsEntity {
			x.entityGraphics(m, o)
		}
		proxyPayload(m, x, &b.Data, &b.DataBits, &b.Str, &b.StrBits, &b.Handles)
	})
	mp.name = func(o *dwg.Object) string {
		if o.IsEntity {
			return "ACAD_PROXY_ENTITY"
		}
		return "ACAD_PROXY_OBJECT"
	}
	// entities are written under this name too; the raw form is told from a genuine AcDbProxyEntity
	// (92/93 graphics and data) by the bit count group 161
	byDXFName["ACAD_PROXY_ENTITY"] = append(byDXFName["ACAD_PROXY_ENTITY"], mp)
	mp.match = func(r *dxf.Record) bool {
		c, _ := r.Value(91)
		_, raw := r.Value(161)
		typ := int((dxf.Group{Value: c}).Int())
		return raw && (typ >= 500 || dwg.IsOpaqueFixedType(typ)) &&
			!slices.Contains(r.Groups, dxf.Group{Code: 102, Value: nativeProxyGroup}) &&
			!slices.Contains(r.Groups, dxf.Group{Code: 102, Value: nativeProxyEntityGroup})
	}
	// the data bits are in the drawing format named by 71; only restorable into that same version
	mp.accept = func(x *ctx, r *dxf.Record) bool {
		v, _ := r.Value(71)
		target := x.outVersion
		if target == "" && x.d.File != nil { // checking against a decoded drawing
			target = x.d.File.Version
		}
		return int((dxf.Group{Value: v}).Int()) == dwg.VersionCode(target)
	}
}

func proxyPayload(m *dxf.Mapper, x *ctx, data *[]byte, dataBits *int, str *[]byte, strBits *int, refs *[]dwg.Ref) {
	if !m.Reading() {
		w := m.Writer()
		if *strBits > 0 {
			w.Int(162, int64(*strBits))
			w.Binary(311, *str)
		}
		w.Int(161, int64(*dataBits))
		w.Binary(310, *data)
		for _, h := range *refs {
			w.Handle(proxyHandleGroup(h.Code), h.H)
		}
		if len(*refs) > 0 {
			w.Int(94, 0)
		}
		return
	}
	readStream := func(sizeCode, binaryCode int, n *int, dst *[]byte) {
		var size int32
		m.Int32(sizeCode, &size)
		m.Binary(binaryCode, dst)
		*n = int(size)
		if size < 0 || (int64(size)+7)/8 != int64(len(*dst)) {
			x.importErr = fmt.Errorf("proxy: group %d declares %d bits for %d bytes", sizeCode, size, len(*dst))
		}
	}
	if m.Has(162) {
		readStream(162, 311, strBits, str)
	}
	readStream(161, 310, dataBits, data)
	for len(m.Rest()) > 0 {
		g := m.Rest()[0]
		if g.Code < 330 || g.Code > 369 {
			break
		}
		*refs = append(*refs, dwg.Ref{Code: proxyHandleCode(g.Code / 10 * 10), H: g.Handle()})
		m.Seek(m.Pos() + 1)
	}
	if m.Peek(94) {
		m.Seek(m.Pos() + 1)
	}
}
