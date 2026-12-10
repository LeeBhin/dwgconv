package conv

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// Some DWGs retain an obsolete VX control or a reserved fixed-type object with
// no owner. Modern DXF has no VX table, and readers erase ownerless proxies.
// A named XRECORD gives the native object a valid carrier and preserves its handle.
const controlKey = "DWGCONV_NATIVE_CONTROL_"
const detachedKey = "DWGCONV_DETACHED_"

// A partially purged block or dictionary can leave native records whose
// owner no longer exists. Keep these records out of live blocks in the DXF.
func detachedHandles(objects []*dwg.Object, live map[uint64]*dwg.Object) map[uint64]bool {
	var pending []uint64
	for _, o := range objects {
		if o.Owner.H != 0 && live[o.Owner.H] == nil {
			pending = append(pending, o.Handle)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	children := make(map[uint64][]uint64)
	for _, o := range objects {
		children[o.Owner.H] = append(children[o.Owner.H], o.Handle)
	}
	detached := make(map[uint64]bool)
	for len(pending) != 0 {
		h := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if !detached[h] {
			detached[h] = true
			pending = append(pending, children[h]...)
		}
	}
	return detached
}

func (x *ctx) wrapNativeRecords(records []*dwg.Object) {
	root := x.d.ByHandle[x.hdr.Vars.DictNamedObjects.H]
	if len(records) == 0 || root == nil || eDict(root) == nil {
		return
	}
	dict := *eDict(root)
	dict.Names, dict.Items = slices.Clone(dict.Names), slices.Clone(dict.Items)
	used := make(map[string]bool, len(dict.Names)+len(records))
	for _, name := range dict.Names {
		used[name] = true
	}
	for _, o := range records {
		kind := controlKey
		if !o.IsUnownedControl() {
			kind = detachedKey
		}
		key := fmt.Sprintf("%s%X", kind, o.Handle)
		for used[key] {
			key += "_"
		}
		used[key] = true
		groups := []dxf.Group{{Code: 1, Value: kind}, {Code: 2, Value: x.d.File.Version}}
		if kind == detachedKey {
			groups = append(groups, dxf.Group{Code: 3, Value: o.TypeName(x.d.Classes.Classes)})
		}
		for raw := o.Raw; len(raw) != 0; {
			n := min(len(raw), 127)
			groups = append(groups, dxf.Group{Code: 310, Value: hex.EncodeToString(raw[:n])})
			raw = raw[n:]
		}
		owner := dwg.Ref{Code: 4, H: root.Handle}
		x.d.ByHandle[o.Handle] = &dwg.Object{Type: 0x4F, Handle: o.Handle, Owner: owner, XDicMiss: true,
			Body: &dwg.XRecord{Cloning: 1, Data: eXRecordData(groups, x.d.Version.R2007, x.d.Text)}}
		dict.Names = append(dict.Names, key)
		dict.Items = append(dict.Items, dwg.Ref{Code: 2, H: o.Handle})
	}
	cp := *root
	cp.Body = &dict
	x.d.ByHandle[cp.Handle] = &cp
}

func (x *ctx) restoreNativeRecords() {
	root := x.d.ByHandle[x.hdr.Vars.DictNamedObjects.H]
	if root == nil || eDict(root) == nil {
		return
	}
	dict := eDict(root)
	var candidates []*dwg.Object
	candidateIndex := make(map[uint64]int)
	remove := make(map[int]bool)
	for i := len(dict.Names) - 1; i >= 0; i-- {
		kind := controlKey
		if strings.HasPrefix(dict.Names[i], detachedKey) {
			kind = detachedKey
		} else if !strings.HasPrefix(dict.Names[i], controlKey) {
			continue
		}
		o := x.d.ByHandle[dict.Items[i].H]
		if o == nil || o.Owner.H != root.Handle {
			continue
		}
		rec, ok := o.Body.(*dwg.XRecord)
		if !ok {
			continue
		}
		g := eXRecordGroups(rec.Data, x.d.Version.R2007, x.d.Text)
		if len(g) < 3 || g[0] != (dxf.Group{Code: 1, Value: kind}) || g[1] != (dxf.Group{Code: 2, Value: x.outVersion}) {
			continue
		}
		start := 2
		if kind == detachedKey {
			if len(g) < 4 || g[2].Code != 3 {
				continue
			}
			start++
		}
		var raw []byte
		for _, part := range g[start:] {
			if part.Code != 310 {
				raw = nil
				break
			}
			chunk, err := hex.DecodeString(part.Value)
			if err != nil {
				raw = nil
				break
			}
			raw = append(raw, chunk...)
		}
		if kind == detachedKey {
			original := x.d.DecodeNativeRecord(raw, o.Handle)
			if original != nil && original.Owner.H != 0 && original.TypeName(x.d.Classes.Classes) == g[2].Value {
				candidates = append(candidates, original)
				candidateIndex[o.Handle] = i
			}
		} else if original := x.d.DecodeUnownedControl(raw, o.Handle); original != nil {
			*o = *original
			remove[i] = true
		}
	}
	detached := detachedHandles(candidates, x.d.ByHandle)
	for _, o := range candidates {
		if detached[o.Handle] {
			*x.d.ByHandle[o.Handle] = *o
			remove[candidateIndex[o.Handle]] = true
		}
	}
	if len(remove) != 0 {
		names, items := dict.Names[:0], dict.Items[:0]
		for i, name := range dict.Names {
			if !remove[i] {
				names = append(names, name)
				items = append(items, dict.Items[i])
			}
		}
		dict.Names, dict.Items = names, items
	}
}
