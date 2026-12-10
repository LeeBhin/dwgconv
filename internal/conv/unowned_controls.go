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

func (x *ctx) wrapUnownedControls(controls []*dwg.Object) {
	root := x.d.ByHandle[x.hdr.Vars.DictNamedObjects.H]
	if len(controls) == 0 || root == nil || eDict(root) == nil {
		return
	}
	dict := *eDict(root)
	dict.Names, dict.Items = slices.Clone(dict.Names), slices.Clone(dict.Items)
	for _, o := range controls {
		key := fmt.Sprintf("%s%X", controlKey, o.Handle)
		for slices.Contains(dict.Names, key) {
			key += "_"
		}
		groups := []dxf.Group{{Code: 1, Value: controlKey}, {Code: 2, Value: x.d.File.Version}}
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

func (x *ctx) restoreUnownedControls() {
	root := x.d.ByHandle[x.hdr.Vars.DictNamedObjects.H]
	if root == nil || eDict(root) == nil {
		return
	}
	dict := eDict(root)
	for i := len(dict.Names) - 1; i >= 0; i-- {
		if !strings.HasPrefix(dict.Names[i], controlKey) {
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
		if len(g) < 3 || g[0] != (dxf.Group{Code: 1, Value: controlKey}) || g[1] != (dxf.Group{Code: 2, Value: x.outVersion}) {
			continue
		}
		var raw []byte
		for _, part := range g[2:] {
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
		if original := x.d.DecodeUnownedControl(raw, o.Handle); original != nil {
			*o = *original
			dict.Names = slices.Delete(dict.Names, i, i+1)
			dict.Items = slices.Delete(dict.Items, i, i+1)
		}
	}
}
