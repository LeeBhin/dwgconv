package conv

import (
	"fmt"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

const vbaEnvelope = "{DWGCONV_VBA_SECTION"

func init() {
	register("VBA_PROJECT", 0x51, func(m *dxf.Mapper, x *ctx, o *dwg.Object, p *dwg.VBAProject) {
		// Carry a writer-specific section envelope separately from the standard
		// project payload so other CAD applications can still open the DXF.
		if m.Reading() {
			for i, g := range m.Record().Groups {
				if g.Code != 102 || g.Value != vbaEnvelope {
					continue
				}
				for _, part := range m.Record().Groups[i+1:] {
					if part.Code != 310 && part.Code != 311 {
						break
					}
					data := dxf.DecodeBinary(part.Value)
					if part.Code == 310 {
						p.Header = append(p.Header, data...)
					} else {
						p.Trailer = append(p.Trailer, data...)
					}
				}
				if len(p.Header) != 16 {
					x.importErr = fmt.Errorf("VBA_PROJECT %X: invalid section prefix length %d", o.Handle, len(p.Header))
				}
				break
			}
		} else if p.CustomEnvelope() {
			w := m.Writer()
			w.Str(102, vbaEnvelope)
			w.Binary(310, p.Header)
			w.Binary(311, p.Trailer)
			w.Str(102, "}")
		}
		m.Subclass("AcDbVbaProject")
		m.Int32(90, &p.Size)
		m.Binary(310, &p.Project)
		if m.Reading() && int64(p.Size) != int64(len(p.Project)) {
			x.importErr = fmt.Errorf("VBA_PROJECT %X: expected %d project bytes, found %d", o.Handle, p.Size, len(p.Project))
		}
	})
}
