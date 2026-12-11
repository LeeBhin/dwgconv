package conv

import (
	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

const splineFormGroup = "{DWGCONV_SPLINE_FORM"
const splineFormMask = 1 | 2 | 32 | 64 | 128 | 1024

type splineForm struct {
	scenario, flags, knotParam int32
	closed, periodic           bool
}

func splineFormFlags(b *dwg.Spline, fit, modern bool) int16 {
	var flags int16
	if b.Closed || (fit && b.Flags1&4 != 0) {
		flags |= 1 | 2
	}
	if b.Periodic {
		flags |= 2
	}
	if fit || (modern && b.Flags1&1 != 0) {
		flags |= 1024
		if b.KnotParam >= 0 && b.KnotParam <= 2 {
			flags |= 32 << b.KnotParam
		}
	}
	return flags
}

func defaultSplineForm(flags int16, fit, modern bool) splineForm {
	s := splineForm{scenario: 1, closed: flags&1 != 0, periodic: flags&2 != 0}
	if modern {
		s.knotParam = 15
		if s.closed {
			s.periodic = false
		}
		if flags&1024 != 0 {
			s.flags = 1
			switch {
			case flags&128 != 0:
				s.knotParam = 2
			case flags&64 != 0:
				s.knotParam = 1
			case flags&32 != 0:
				s.knotParam = 0
			}
		}
	}
	if fit {
		s.scenario, s.closed, s.periodic = 2, false, false
		if modern {
			s.scenario, s.flags = 1, 9
			if s.knotParam == 15 {
				s.knotParam = 0
			}
			if flags&1 != 0 {
				s.flags |= 4
			}
		}
	}
	return s
}

// DXF can report a closed curve as periodic for either native periodicity.
// The modern DWG also stores the editing method separately from the point layout.
func writeSplineForm(w *dxf.Writer, b *dwg.Spline, modern bool) {
	fit := b.FitLayout(modern)
	flags := splineFormFlags(b, fit, modern)
	s := splineForm{b.Scenario, b.Flags1, b.KnotParam, b.Closed, b.Periodic}
	if s == defaultSplineForm(flags, fit, modern) {
		return
	}
	w.Str(102, splineFormGroup)
	w.Int(90, int64(flags))
	w.Bool(290, modern)
	w.Int(91, int64(s.scenario))
	w.Int(92, int64(s.flags))
	w.Int(93, int64(s.knotParam))
	w.Bool(291, s.closed)
	w.Bool(292, s.periodic)
	w.Str(102, "}")
}

func readSplineForm(r *dxf.Record, b *dwg.Spline, flags int16, fit, modern bool) {
	s := defaultSplineForm(flags, fit, modern)
	v := integerGroup(r.Groups, splineFormGroup, 90, 290, 91, 92, 93, 291, 292)
	if v != nil && v[0] == int64(flags&splineFormMask) && (v[1] != 0) == modern {
		native := dwg.Spline{Scenario: int32(v[2]), Flags1: int32(v[3]), KnotParam: int32(v[4]), Closed: v[5] != 0, Periodic: v[6] != 0}
		if native.FitLayout(modern) == fit && splineFormFlags(&native, fit, modern) == flags&splineFormMask {
			s = splineForm{native.Scenario, native.Flags1, native.KnotParam, native.Closed, native.Periodic}
		}
	}
	b.Scenario, b.Flags1, b.KnotParam, b.Closed, b.Periodic = s.scenario, s.flags, s.knotParam, s.closed, s.periodic
}
