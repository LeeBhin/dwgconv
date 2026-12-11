package conv

import (
	"slices"
	"strings"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func init() {
	register("LAYOUT", 0x52, func(m *dxf.Mapper, x *ctx, o *dwg.Object, b *dwg.Layout) {
		ePlotSettings(m, x, &b.PlotSettings)
		m.Subclass("AcDbLayout")
		m.Str(1, &b.Name)
		m.Int16(70, &b.Flags)
		m.Int32(71, &b.TabOrder)
		m.Point2(10, &b.LimMin)
		m.Point2(11, &b.LimMax)
		m.Point3(12, &b.InsBase)
		m.Point3(14, &b.ExtMin)
		m.Point3(15, &b.ExtMax)
		m.Float(146, &b.Elevation)
		m.Point3(13, &b.UCSOrigin)
		m.Point3(16, &b.UCSXAxis)
		m.Point3(17, &b.UCSYAxis)
		m.Int16(76, &b.OrthoViewType)
		x.HandleRef(m, 330, &b.BlockRecord, 4)
		x.HandleRefOpt(m, 331, &b.LastViewport, 4)
		x.HandleRefOpt(m, 345, &b.NamedUCS, 5)
		x.HandleRefOpt(m, 346, &b.BaseUCS, 5)
		if m.Reading() {
			b.Viewports = x.blockViewports(b.BlockRecord.H)
			restoreLayoutViewportOrder(m.Record(), b)
		}
	})
	register("PLOTSETTINGS", 0, func(m *dxf.Mapper, x *ctx, o *dwg.Object, b *dwg.PlotSettingsObj) {
		ePlotSettings(m, x, &b.PlotSettings)
	})
}

const layoutViewportsGroup = "{DWGCONV_LAYOUT_VIEWPORTS"

func (x *ctx) blockViewports(handle uint64) []dwg.Ref {
	block := x.d.ByHandle[handle]
	if block == nil {
		return nil
	}
	header, ok := block.Body.(*dwg.BlockHeader)
	if !ok {
		return nil
	}
	var ports []dwg.Ref
	for _, r := range header.Entities {
		if view := x.d.ByHandle[r.H]; view != nil && view.Type == 0x22 {
			ports = append(ports, dwg.Ref{Code: 4, H: r.H})
		}
	}
	return ports
}

// Standard DXF lists viewports in the layout block. Occasionally DWG stores
// a different selection or order. Keep that override only while the block
// still contains the same viewports after DXF editing.
func (x *ctx) exportLayoutViewports(w *dxf.Writer, layout *dwg.Layout) {
	derived := x.blockViewports(layout.BlockRecord.H)
	if slices.Equal(derived, layout.Viewports) {
		return
	}
	w.Str(102, layoutViewportsGroup)
	for _, r := range derived {
		w.Handle(332, r.H)
	}
	for _, r := range layout.Viewports {
		w.Handle(331, r.H)
	}
	w.Str(102, "}")
}

func restoreLayoutViewportOrder(record *dxf.Record, layout *dwg.Layout) {
	i := slices.Index(record.Groups, dxf.Group{Code: 102, Value: layoutViewportsGroup})
	if i < 0 {
		return
	}
	groups := record.Groups[i+1:]
	for _, r := range layout.Viewports {
		if len(groups) == 0 || groups[0].Code != 332 || groups[0].Handle() != r.H {
			return
		}
		groups = groups[1:]
	}
	var stored []dwg.Ref
	for len(groups) > 0 && groups[0].Code == 331 {
		stored = append(stored, dwg.Ref{Code: 4, H: groups[0].Handle()})
		groups = groups[1:]
	}
	if len(groups) > 0 && groups[0] == (dxf.Group{Code: 102, Value: "}"}) {
		layout.Viewports = stored
	}
}

// ePlotSettings binds the AcDbPlotSettings part (§20.4.84). The plot view (a VIEW handle in DWG) is written by name.
func ePlotSettings(m *dxf.Mapper, x *ctx, p *dwg.PlotSettings) {
	m.Subclass("AcDbPlotSettings")
	m.Str(1, &p.PageSetupName)
	m.Str(2, &p.PrinterConfig)
	m.Str(4, &p.PaperSize)
	view := x.names[p.PlotView.H]
	m.Str(6, &view)
	if m.Reading() && view != "" {
		if h, ok := x.byName["VIEW"][strings.ToUpper(view)]; ok {
			p.PlotView = dwg.Ref{Code: 5, H: h}
		}
	}
	m.Float(40, &p.LeftMargin)
	m.Float(41, &p.BottomMargin)
	m.Float(42, &p.RightMargin)
	m.Float(43, &p.TopMargin)
	m.Float(44, &p.PaperWidth)
	m.Float(45, &p.PaperHeight)
	m.Float(46, &p.PlotOrigin[0])
	m.Float(47, &p.PlotOrigin[1])
	m.Float(48, &p.WindowMin[0])
	m.Float(49, &p.WindowMin[1])
	m.Float(140, &p.WindowMax[0])
	m.Float(141, &p.WindowMax[1])
	m.Float(142, &p.RealWorldUnits)
	m.Float(143, &p.DrawingUnits)
	m.Int16(70, &p.PlotLayoutFlags)
	m.Int16(72, &p.PaperUnits)
	m.Int16(73, &p.PlotRotation)
	m.Int16(74, &p.PlotType)
	m.Str(7, &p.CurrentStyleSheet)
	m.Int16(75, &p.ScaleType)
	m.Int16(76, &p.ShadePlotMode)
	m.Int16(77, &p.ShadePlotResLvl)
	m.Int16(78, &p.ShadePlotDPI)
	m.Float(147, &p.ScaleFactor)
	m.Float(148, &p.PaperImageOrigin[0])
	m.Float(149, &p.PaperImageOrigin[1])
}
