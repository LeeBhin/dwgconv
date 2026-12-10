package conv

import (
	"fmt"
	"maps"
	"slices"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// R2010+ DWG embeds named cell styles in TABLESTYLE. DXF carries them in
// a CELLSTYLEMAP owned by the style's extension dictionary.
const cellStyleMapKey = "ACAD_ROUNDTRIP_2008_TABLESTYLE_CELLSTYLEMAP"

func cellStyleMapHandle(dict *dwg.Dictionary) uint64 {
	if dict != nil {
		for i, name := range dict.Names {
			if name == cellStyleMapKey {
				return dict.Items[i].H
			}
		}
	}
	return 0
}

// withDictItem updates a DXF-only dictionary copy without modifying the source DWG.
func withDictItem(dict *dwg.Dictionary, key string, handle uint64) *dwg.Dictionary {
	cp := *dict
	cp.Names, cp.Items = slices.Clone(dict.Names), slices.Clone(dict.Items)
	item := dwg.Ref{Code: 2, H: handle}
	if i := slices.Index(cp.Names, key); i >= 0 {
		cp.Items[i] = item
	} else {
		cp.Names = append(cp.Names, key)
		cp.Items = append(cp.Items, item)
	}
	return &cp
}

func (x *ctx) prepareDXFObjects() {
	var styles, records []*dwg.Object
	detached := detachedHandles(x.d.Objects, x.d.ByHandle)
	if len(detached) != 0 {
		// Block membership takes precedence over a stale owner handle. Also
		// retain ATTRIB/VERTEX/SEQEND records listed by a live entity.
		for h := range x.blockOwner {
			delete(detached, h)
			if o := x.d.ByHandle[h]; o != nil {
				sub, seq := ownedSubEntities(o)
				delete(detached, seq.H)
				for _, r := range sub {
					delete(detached, r.H)
				}
			}
		}
	}
	for _, o := range x.d.Objects {
		if _, ok := o.Body.(*dwg.TableStyle); ok && x.d.Version.R2010 {
			styles = append(styles, o)
		}
		if o.IsUnownedControl() || (detached[o.Handle] && o.DecodeErr == nil && len(o.Raw) > 0) {
			records = append(records, o)
		}
	}
	if len(styles)+len(records) == 0 {
		return
	}
	// Allocate DXF-only records in a private copy of the handle map.
	d := *x.d
	d.ByHandle = maps.Clone(d.ByHandle)
	d.Objects = slices.Clone(d.Objects)
	x.d = &d
	x.wrapNativeRecords(records)
	if len(styles) > 0 {
		x.addTableStyleMaps(styles)
		x.addStyleRecomposeRecord(styles)
	}
	for i, o := range d.Objects {
		d.Objects[i] = d.ByHandle[o.Handle]
	}
}

func (x *ctx) addTableStyleMaps(styles []*dwg.Object) {
	d := x.d
	ct := *d.Classes
	ct.Classes = slices.Clone(ct.Classes)
	d.Classes = &ct
	next := x.hdr.Vars.HANDSEED.H
	for h := range d.ByHandle {
		next = max(next, h+1)
	}
	class := slices.IndexFunc(ct.Classes, func(k dwg.Class) bool { return k.DXFName == "CELLSTYLEMAP" })
	if class < 0 {
		class = len(ct.Classes)
		ct.MaxNum = int16(500 + class)
		ct.Classes = append(ct.Classes, dwg.Class{Num: ct.MaxNum, DXFName: "CELLSTYLEMAP", CppName: "AcDbCellStyleMap",
			AppName: "ObjectDBX Classes", ProxyFlags: 1152, ItemClass: 0x1F3})
	}
	for _, style := range styles {
		cells := style.Body.(*dwg.TableStyle).CellStyles
		var dict *dwg.Dictionary
		dictObj := d.ByHandle[style.XDic.H]
		if !style.XDicMiss && dictObj != nil {
			var ok bool
			dict, ok = dictObj.Body.(*dwg.Dictionary)
			if !ok {
				continue
			}
		}
		if dict == nil {
			dict = &dwg.Dictionary{HardOwner: 1, Cloning: 1}
			dictObj = &dwg.Object{Handle: next, Type: 0x2A, Owner: dwg.Ref{Code: 4, H: style.Handle}, XDicMiss: true, Body: dict}
			d.Add(dictObj)
			next++
			copyStyle := *style
			copyStyle.XDicMiss, copyStyle.XDic = false, dwg.Ref{Code: 3, H: dictObj.Handle}
			d.ByHandle[style.Handle] = &copyStyle
		}
		h := cellStyleMapHandle(dict)
		if existing := d.ByHandle[h]; existing != nil {
			if _, ok := existing.Body.(*dwg.CellStyleMap); !ok {
				continue
			}
			copyMap := *existing
			copyMap.Body = &dwg.CellStyleMap{CellStyles: cells}
			d.ByHandle[h] = &copyMap
			continue
		}
		copyObj := *dictObj
		copyObj.Body = withDictItem(dict, cellStyleMapKey, next)
		d.ByHandle[dictObj.Handle] = &copyObj
		owner := dwg.Ref{Code: 4, H: dictObj.Handle}
		d.Add(&dwg.Object{Handle: next, Type: 500 + class, XDicMiss: true, Owner: owner,
			Reactors: []dwg.Ref{owner}, Body: &dwg.CellStyleMap{CellStyles: cells}})
		ct.Classes[class].Count++
		next++
	}
	x.hdr.Vars.HANDSEED.H = next
}

// CAD readers apply the cell maps only to styles listed in the named-object
// dictionary's ACDB_RECOMPOSE_DATA XRECORD. Its payload is version 1 followed
// by one soft pointer (330) per object to recompose.
func (x *ctx) addStyleRecomposeRecord(styles []*dwg.Object) {
	const key = "ACDB_RECOMPOSE_DATA"
	d := x.d
	root := d.ByHandle[x.hdr.Vars.DictNamedObjects.H]
	if root == nil || eDict(root) == nil {
		return
	}
	dict := eDict(root)
	i := slices.Index(dict.Names, key)
	var obj *dwg.Object
	if i >= 0 {
		obj = d.ByHandle[dict.Items[i].H]
	}
	groups := []dxf.Group{{Code: 90, Value: "1"}}
	rec := dwg.XRecord{Cloning: 1}
	if obj != nil {
		existing, ok := obj.Body.(*dwg.XRecord)
		if !ok {
			return
		}
		rec = *existing
		groups = eXRecordGroups(rec.Data, d.Version.R2007, d.Text)
		if len(groups) == 0 || groups[0] != (dxf.Group{Code: 90, Value: "1"}) {
			return
		}
	}
	listed := make(map[uint64]bool, len(groups))
	for _, g := range groups {
		if g.Code == 330 {
			listed[g.Handle()] = true
		}
	}
	for _, s := range styles {
		attached := d.ByHandle[d.ByHandle[s.Handle].XDic.H]
		if attached != nil && cellStyleMapHandle(eDict(attached)) != 0 && !listed[s.Handle] {
			groups = append(groups, dxf.Group{Code: 330, Value: fmt.Sprintf("%X", s.Handle)})
		}
	}
	if len(groups) < 2 {
		return
	}
	rec.Data = eXRecordData(groups, d.Version.R2007, d.Text)
	if obj != nil {
		cp := *obj
		cp.Body = &rec
		d.ByHandle[obj.Handle] = &cp
		return
	}
	next := x.hdr.Vars.HANDSEED.H
	x.hdr.Vars.HANDSEED.H++
	owner := dwg.Ref{Code: 4, H: root.Handle}
	d.Add(&dwg.Object{Type: 0x4f, Handle: next, Owner: owner, Reactors: []dwg.Ref{owner}, XDicMiss: true, Body: &rec})
	copyRoot := *root
	copyRoot.Body = withDictItem(dict, key, next)
	d.ByHandle[root.Handle] = &copyRoot
}

func (x *ctx) restoreTableStyleMaps() {
	if !x.d.Version.R2010 {
		return
	}
	for _, o := range x.d.Objects {
		style, ok := o.Body.(*dwg.TableStyle)
		dict := x.d.ByHandle[o.XDic.H]
		if !ok || o.XDicMiss || dict == nil {
			continue
		}
		if obj := x.d.ByHandle[cellStyleMapHandle(eDict(dict))]; obj != nil {
			if m, ok := obj.Body.(*dwg.CellStyleMap); ok {
				style.CellStyles = m.CellStyles
			}
		}
	}
}
