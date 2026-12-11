package conv

import (
	"math"
	"slices"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func TestLeaderHookDXFVerticesAndEdits(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	ds := &dwg.DimStyle{TableEntry: dwg.TableEntry{Name: "Notes"}, DIMASZ: 2, DIMSCALE: 20}
	d.Add(&dwg.Object{Type: 0x45, Handle: 6, Body: ds})
	x := newCtx(d)
	x.addName("APPID", "ACAD", 7)
	override := []dxf.Group{
		{Code: 1000, Value: "DSTYLE"}, {Code: 1002, Value: "{"},
		{Code: 1070, Value: "40"}, {Code: 1040, Value: "100"},
		{Code: 1070, Value: "41"}, {Code: 1040, Value: "3"}, {Code: 1002, Value: "}"},
	}
	end := [3]float64{10, 10, 1}
	native := [][3]float64{{1, 2, 1}, end}
	for _, tc := range []struct {
		name               string
		positive, override bool
		knee               [3]float64
	}{
		{"style", false, false, [3]float64{10, 8, 1}},
		{"entity override", true, true, [3]float64{10, 13, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &dwg.Leader{Points: slices.Clone(native), XDir: [3]float64{0, 2, 0}, HookXDir: tc.positive, DimStyle: dwg.Ref{Code: 5, H: 6}}
			o := &dwg.Object{Handle: 20, IsEntity: true, Ent: &dwg.EntityCommon{}, Body: b}
			if tc.override {
				o.EED = []dwg.EED{{App: dwg.Ref{Code: 5, H: 7}, Data: groupsToEED(override, true, d.Text)}}
			}
			r := fidelityRecord(t, x, o)
			if !slices.Equal(b.Points, native) {
				t.Fatal("export changed native vertices")
			}
			m := dxf.NewReadMapper(r)
			m.Subclass("AcDbLeader")
			var flag int16
			m.Int16(75, &flag)
			if flag != 1 || m.Count(76, 0) != 3 {
				t.Fatal("missing explicit DXF hook")
			}
			for _, want := range [][3]float64{native[0], tc.knee, end} {
				var got [3]float64
				m.Point3(10, &got)
				if got != want {
					t.Fatalf("DXF vertex %v, want %v", got, want)
				}
			}
			if tc.positive {
				// Other DXF writers use the default direction on explicit hooks.
				r.Groups = slices.DeleteFunc(r.Groups, func(g dxf.Group) bool { return g.Code == 74 })
			}
			back := x.importRecord(r, true).Body.(*dwg.Leader)
			if !slices.Equal(back.Points, native) || back.HookXDir != tc.positive {
				t.Fatalf("native points %v, direction %v", back.Points, back.HookXDir)
			}
			seen := 0
			for i, g := range r.Groups {
				if g.Code == 10 {
					seen++
					if seen == 2 {
						r.Groups[i].Value = "11.25"
						break
					}
				}
			}
			want := [][3]float64{native[0], {11.25, tc.knee[1], 1}, end}
			if got := x.importRecord(r, true).Body.(*dwg.Leader).Points; !slices.Equal(got, want) {
				t.Fatalf("edited vertices %v, want %v", got, want)
			}
		})
	}
}

func TestLeaderHookConditions(t *testing.T) {
	d := dwg.NewDocument("AC1032", 30)
	d.Add(&dwg.Object{Type: 0x45, Handle: 6, Body: &dwg.DimStyle{DIMASZ: 2}})
	x := newCtx(d)
	for _, tc := range []struct {
		angle            float64
		path, annotation int16
		want             bool
	}{
		{14.9, 0, 0, false}, {15.1, 0, 0, true}, {165.1, 0, 0, false},
		{16, 0, 1, true}, {90, 0, 2, false}, {45, 0, 3, false}, {60, 1, 0, false},
	} {
		b := &dwg.Leader{DimStyle: dwg.Ref{H: 6}, PathType: tc.path, AnnotType: tc.annotation}
		angle := tc.angle * math.Pi / 180
		_, ok := x.leaderKnee(&dwg.Object{}, b, [3]float64{}, [3]float64{math.Cos(angle), math.Sin(angle), 0})
		if ok != tc.want {
			t.Errorf("angle %g, path %d, annotation %d: hook %v", tc.angle, tc.path, tc.annotation, ok)
		}
	}
	if _, ok := leaderArrowOverride([]dxf.Group{{Code: 1000, Value: "Other"}, {Code: 1002, Value: "{"}, {Code: 1070, Value: "41"}, {Code: 1040, Value: "99"}}); ok {
		t.Fatal("unrelated xdata became an arrow size override")
	}
}
