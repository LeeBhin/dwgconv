package conv

import (
	"github.com/LeeBhin/dwgconv/internal/dwg"
)

// eODAOmits reports whether ODA leaves the object with handle h out of the DXF. The set is computed
// once per conversion and kept in the ctx (not globally), so concurrent conversions stay separate.
func eODAOmits(x *ctx, h uint64) bool {
	if x.omitted == nil {
		x.omitted = eComputeOmitted(x.d)
	}
	if x.d.ByHandle[h] == nil {
		return true
	}
	return x.omitted[h]
}

func eDict(o *dwg.Object) *dwg.Dictionary {
	switch b := o.Body.(type) {
	case *dwg.Dictionary:
		return b
	case *dwg.DictionaryWithDefault:
		return &b.Dictionary
	}
	return nil
}

func eComputeOmitted(d *dwg.Document) map[uint64]bool {
	set := map[uint64]bool{}
	var subtree func(h uint64)
	subtree = func(h uint64) {
		o := d.ByHandle[h]
		if o == nil || set[h] {
			return
		}
		set[h] = true
		if dd := eDict(o); dd != nil {
			for _, it := range dd.Items {
				if t := d.ByHandle[it.H]; t != nil && t.Owner.H == h {
					subtree(it.H)
				}
			}
		}
	}
	isDict := func(o *dwg.Object) bool { return o != nil && eDict(o) != nil }
	for _, o := range d.Objects {
		name := o.TypeName(d.Classes.Classes)
		if name == "SPATIAL_INDEX" {
			set[o.Handle] = true
		}
		if (name == "XRECORD" || isDict(o)) && o.Owner.H != 0 && d.ByHandle[o.Owner.H] == nil {
			subtree(o.Handle)
		}
	}
	return set
}
