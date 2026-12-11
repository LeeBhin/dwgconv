package conv

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// DXF has no section for the DWG file-dependency list. Carry it on the
// named-object dictionary, where applications can skip the entire 102 group.
const fileDependenciesGroup = "{DWGCONV_FILE_DEPENDENCIES"

func (x *ctx) exportFileDependencies(w *dxf.Writer) {
	section := x.d.File.Section("AcDb:FileDepList")
	if section == nil {
		return
	}
	w.Str(102, fileDependenciesGroup)
	w.Bool(290, x.d.Version.R2007)
	w.Int(70, int64(x.d.Codepage))
	w.Int(90, int64(len(section.Data)))
	w.Binary(310, section.Data)
	w.Str(102, "}")
}

func (x *ctx) importFileDependencies(r *dxf.Record) error {
	i := slices.Index(r.Groups, dxf.Group{Code: 102, Value: fileDependenciesGroup})
	if i < 0 {
		return nil
	}
	g := r.Groups[i+1:]
	if len(g) < 4 || g[0].Code != 290 || g[1].Code != 70 || g[2].Code != 90 {
		return fmt.Errorf("file dependencies: invalid section descriptor")
	}
	wide, cp, size := g[0].Int(), g[1].Int(), g[2].Int()
	if (wide != 0 && wide != 1) || cp < 0 || cp > 65535 || size < 0 {
		return fmt.Errorf("file dependencies: invalid encoding or size")
	}
	g = g[3:]
	var raw []byte
	for len(g) > 0 && g[0].Code == 310 {
		b, err := hex.DecodeString(strings.TrimSpace(g[0].Value))
		if err != nil {
			return fmt.Errorf("file dependencies: %w", err)
		}
		raw = append(raw, b...)
		g = g[1:]
	}
	if len(g) == 0 || g[0] != (dxf.Group{Code: 102, Value: "}"}) || int64(len(raw)) != size {
		return fmt.Errorf("file dependencies: incomplete section with %d of %d bytes", len(raw), size)
	}
	source := dwg.Version{R2007: wide == 1}
	list, err := dwg.DecodeFileDepList(raw, source, dwg.TextCodecFor(int(cp)))
	if err != nil {
		return fmt.Errorf("file dependencies: %w", err)
	}
	if source.R2007 != x.d.Version.R2007 || (!source.R2007 && int(cp) != x.d.Codepage) {
		raw = list.Encode(x.d.Version, x.d.Text)
	}
	x.fileDependencies = raw
	return nil
}
