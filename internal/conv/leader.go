package conv

import (
	"math"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// DWG stores the attachment point and the vertices leading to it. DXF also
// stores the corner of the hook for an angled straight leader with text or a
// tolerance annotation. Its length is DIMASZ in drawing units.
func (x *ctx) leaderKnee(o *dwg.Object, b *dwg.Leader, from, end [3]float64) ([3]float64, bool) {
	if b.PathType != 0 || (b.AnnotType != 0 && b.AnnotType != 1) {
		return end, false
	}
	axis := b.XDir
	if axis == [3]float64{} {
		axis[0] = 1
	}
	d := [3]float64{end[0] - from[0], end[1] - from[1], end[2] - from[2]}
	axisLen := math.Hypot(math.Hypot(axis[0], axis[1]), axis[2])
	dist := math.Hypot(math.Hypot(d[0], d[1]), d[2])
	var cosine float64
	for j := range axis {
		axis[j] /= axisLen
		cosine += axis[j] * (d[j] / dist)
	}
	if !(math.Abs(cosine) < math.Cos(15*math.Pi/180)) {
		return end, false // parallel, degenerate, or non-finite segment
	}
	size := x.leaderArrowSize(o, b)
	if !(size > 0) || math.IsInf(size, 0) {
		return end, false
	}
	if !b.HookXDir {
		size = -size
	}
	for j := range end {
		end[j] += axis[j] * size
	}
	return end, true
}

func (x *ctx) leaderArrowSize(o *dwg.Object, b *dwg.Leader) float64 {
	app := x.byName["APPID"]["ACAD"]
	for _, e := range o.EED {
		if app == 0 || e.App.H != app {
			continue
		}
		groups, ok := eedToGroups(e.Data, x.d.Version.R2007, x.d.Text)
		if !ok {
			continue
		}
		if size, ok := leaderArrowOverride(groups); ok {
			return size
		}
	}
	if o := x.d.ByHandle[b.DimStyle.H]; o != nil {
		if ds, ok := o.Body.(*dwg.DimStyle); ok {
			return ds.DIMASZ
		}
	}
	if x.hdr != nil {
		return x.hdr.Vars.DIMASZ
	}
	return 0
}

// Overrides are alternating parameter IDs and values within ACAD's DSTYLE list.
func leaderArrowOverride(groups []dxf.Group) (float64, bool) {
	start := dxf.Group{Code: 1000, Value: "DSTYLE"}
	open := dxf.Group{Code: 1002, Value: "{"}
	for i := 0; i+1 < len(groups); i++ {
		if groups[i] != start || groups[i+1] != open {
			continue
		}
		for j := i + 2; j+1 < len(groups) && groups[j].Code == 1070; j += 2 {
			if groups[j].Int() == 41 && groups[j+1].Code == 1040 {
				return groups[j+1].Float(), true
			}
		}
	}
	return 0, false
}

// Only collapse a matching generated corner, after the entity's own dimension
// overrides have been read. Extra vertices moved by a DXF editor stay explicit.
func (x *ctx) removeDerivedLeaderKnee(o *dwg.Object, b *dwg.Leader) {
	last := len(b.Points) - 1
	if last < 2 {
		return
	}
	knee, ok := x.leaderKnee(o, b, b.Points[last-2], b.Points[last])
	if !ok {
		return
	}
	for j, v := range knee {
		ulp := math.Abs(math.Nextafter(v, math.Inf(1)) - v)
		if math.Abs(v-b.Points[last-1][j]) > 8*ulp {
			return
		}
	}
	b.Points[last-1] = b.Points[last]
	b.Points = b.Points[:last]
}
