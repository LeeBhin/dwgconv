package conv

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

const modelerDisplayGroup = "{DWGCONV_MODELER_DISPLAY"

// Modern DXF carries the solid geometry in ACDSDATA and its revision in the
// entity. Use an application group for the additional DWG wireframe and
// subentity properties, which a standard REGION or 3DSOLID cannot express.
func (x *ctx) exportModelerDisplay(w *dxf.Writer, o *dwg.Object, b *dwg.Acis) {
	if !b.Wireframe && b.Empty2 && len(b.Materials) == 0 && len(b.VisualStyles) == 0 &&
		b.HasHistory == (o.Type == 0x26) && (b.HistoryID.H == 0 || o.Type == 0x26) {
		return
	}
	// A minimal native envelope supplies bounds, handle validation and a CRC.
	// It contains neither the SAB nor any common entity properties.
	packet := &dwg.Object{Type: o.Type, Handle: o.Handle, IsEntity: true, XDicMiss: true,
		Ent: &dwg.EntityCommon{EntMode: 2, LtypeScale: 1}, Body: b}
	digest := sha256.Sum256(b.Data.File)
	w.Str(102, modelerDisplayGroup)
	w.Str(1, hex.EncodeToString(digest[:]))
	w.Str(2, x.d.File.Version)
	w.Binary(310, packet.Encode(x.d.Version, x.d.Text))
	w.Str(102, "}")
}

func (x *ctx) restoreModelerDisplay(r *dxf.Record, o *dwg.Object, b *dwg.Acis) {
	i := slices.Index(r.Groups, dxf.Group{Code: 102, Value: modelerDisplayGroup})
	if i < 0 {
		return
	}
	g := r.Groups[i+1:]
	digest := sha256.Sum256(b.Data.File)
	if len(g) < 4 || g[0] != (dxf.Group{Code: 1, Value: hex.EncodeToString(digest[:])}) ||
		g[1] != (dxf.Group{Code: 2, Value: x.outVersion}) {
		return
	}
	packet := readNativeGroup(x.d, g[2:], o.Handle)
	if packet == nil || packet.Type != o.Type {
		return
	}
	stored := packet.Body.(*dwg.Acis)
	b.AcisDisplay = stored.AcisDisplay
	if o.Type != 0x26 || b.HistoryID.H == stored.HistoryID.H {
		b.HasHistory, b.HistoryID = stored.HasHistory, stored.HistoryID
	}
}

// readNativeGroup decodes the binary chunks through the closing application-group delimiter.
func readNativeGroup(d *dwg.Document, g []dxf.Group, handle uint64) *dwg.Object {
	var raw []byte
	for len(g) > 0 && g[0].Code == 310 {
		chunk, err := hex.DecodeString(g[0].Value)
		if err != nil {
			return nil
		}
		raw = append(raw, chunk...)
		g = g[1:]
	}
	if len(g) == 0 || g[0] != (dxf.Group{Code: 102, Value: "}"}) {
		return nil
	}
	return d.DecodeNativeRecord(raw, handle)
}
