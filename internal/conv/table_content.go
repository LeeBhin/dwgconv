package conv

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

const tableContentGroup = "{DWGCONV_TABLE_CONTENT"

// DXF's classic grid can only represent one content per cell. Keep the modern
// content, row and column styles, and break settings alongside that editable grid.
func (x *ctx) exportTableContent(w *dxf.Writer, o *dwg.Object, b *dwg.Table) {
	classic := *b
	classic.ClassicFromContent()
	hash := sha256.New()
	grid := dxf.NewWriter(hash)
	grid.UnescapeU = w.UnescapeU
	cTableGrid(dxf.NewWriteMapper(grid), x, &classic)
	grid.Flush()

	packet := &dwg.Object{Type: o.Type, Handle: o.Handle, IsEntity: true, XDicMiss: true,
		Ent: &dwg.EntityCommon{EntMode: 2, LtypeScale: 1}, Body: b}
	w.Str(102, tableContentGroup)
	w.Str(300, x.d.File.Version)
	w.Str(301, hex.EncodeToString(hash.Sum(nil)))
	w.Binary(310, packet.Encode(x.d.Version, x.d.Text))
	w.Str(102, "}")
}

func (x *ctx) restoreTableContent(r *dxf.Record, o *dwg.Object, b *dwg.Table) {
	i := slices.Index(r.Groups, dxf.Group{Code: 102, Value: tableContentGroup})
	if i < 0 || i+3 >= len(r.Groups) || r.Groups[i+1].Code != 300 || r.Groups[i+2].Code != 301 {
		return
	}
	ver := r.Groups[i+1].Value
	if ver != "AC1024" && ver != "AC1027" && ver != "AC1032" {
		return
	}
	start := slices.Index(r.Groups, dxf.Group{Code: 100, Value: "AcDbTable"})
	if start < 0 {
		return
	}
	hash := sha256.New()
	grid := dxf.NewWriter(hash)
	for _, g := range r.Groups[start:] {
		if g.Code >= 1000 { // extended entity data follows the table fields
			break
		}
		grid.Group(g)
	}
	grid.Flush()
	if hex.EncodeToString(hash.Sum(nil)) != r.Groups[i+2].Value {
		return // an edit to the DXF grid takes precedence
	}
	source := x.d
	if ver != x.outVersion {
		source = dwg.NewDocument(ver, x.d.Codepage)
		source.Classes = x.d.Classes
	}
	packet := readNativeGroup(source, r.Groups[i+3:], o.Handle)
	if packet == nil {
		return
	}
	s, ok := packet.Body.(*dwg.Table)
	if !ok {
		return
	}
	b.Content, b.Unknown38 = s.Content, s.Unknown38
	b.HasBreak, b.Break, b.Ranges = s.HasBreak, s.Break, s.Ranges
	b.Unknown2010, b.UnknownH, b.UnknownBL = s.Unknown2010, s.UnknownH, s.UnknownBL
	if source.Version.R2013 == x.d.Version.R2013 {
		b.Unknown2010B, b.Unknown2013 = s.Unknown2010B, s.Unknown2013
	}
}
