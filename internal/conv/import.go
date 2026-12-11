package conv

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LeeBhin/dwgconv/internal/container"
	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// Versions FromDXF can write, by the names users know.
var outVersions = map[string]string{"R2004": "AC1018", "R2007": "AC1021", "R2010": "AC1024", "R2013": "AC1027", "R2018": "AC1032"}

// DefaultOutVersion is the DWG version written when none is given (as the BricsCAD export did).
const DefaultOutVersion = "R2018"

// fileMaint is the maintenance release byte (file offset 0x0B) written per version, as the
// AutoCAD versions that introduced each format write it.
var fileMaint = map[string]byte{"AC1018": 104, "AC1021": 50, "AC1024": 6, "AC1027": 125, "AC1032": 0}

// rootDictEntries maps named-object dictionary entries to header handle fields.
var rootDictEntries = map[string]string{
	"ACAD_GROUP": "DictGroup", "ACAD_MLINESTYLE": "DictMLineStyle", "ACAD_LAYOUT": "DictLayouts",
	"ACAD_PLOTSETTINGS": "DictPlotSettings", "ACAD_PLOTSTYLENAME": "DictPlotStyles",
	"ACAD_MATERIAL": "DictMaterials", "ACAD_COLOR": "DictColors", "ACAD_VISUALSTYLE": "DictVisualStyle",
}

// controlField maps a DXF table name to the header field holding its control object.
var controlField = map[string]string{
	"VPORT": "VportControl", "LTYPE": "LtypeControl", "LAYER": "LayerControl", "STYLE": "StyleControl",
	"VIEW": "ViewControl", "UCS": "UCSControl", "APPID": "AppIDControl", "DIMSTYLE": "DimStyleControl",
	"BLOCK_RECORD": "BlockControl",
}

// FromDXF builds a DWG of the given version (R2004, R2007, R2010, R2013 or R2018) from a parsed DXF.
// warnings lists the record types that were skipped (no mapping), as "TYPE×count".
func FromDXF(f *dxf.File, version string) (dwgData []byte, warnings []string, err error) {
	ver, ok := outVersions[strings.ToUpper(version)]
	if !ok {
		return nil, nil, fmt.Errorf("unsupported output version %q (R2004, R2007, R2010, R2013, R2018)", version)
	}
	f = withDefaults(f) // DXF with entities only: complete it with the default drawing
	cp := dwg.CodepageNumber(headerString(f, "$DWGCODEPAGE"))
	d := dwg.NewDocument(ver, cp)
	x := &ctx{d: d, names: map[uint64]string{}, byName: map[string]map[string]uint64{}, outVersion: ver}

	x.importClasses(f.Section("CLASSES"))
	x.registerNames(f)
	x.importAcds(f)
	mleaderApp := x.reserveMLeaderVerApp(f)
	x.hdr = x.importHeader(f.Section("HEADER"))
	x.measurement = 1
	if m := headerString(f, "$MEASUREMENT"); m != "" {
		x.measurement = int16((dxf.Group{Value: m}).Int())
	}
	x.ms = x.byName["BLOCK_RECORD"]["*MODEL_SPACE"]
	x.ps = x.byName["BLOCK_RECORD"]["*PAPER_SPACE"]

	var warn []string
	skip := map[string]bool{}
	for _, t := range strings.Split(os.Getenv("DWGCONV_SKIP"), ",") {
		skip[t] = t != ""
	}
	omittedTableHelpers := make(map[uint64]bool)
	if section := f.Section("OBJECTS"); section != nil {
		for _, r := range section.Records {
			if r.Type == "TABLECONTENT" || r.Type == "TABLEGEOMETRY" {
				omittedTableHelpers[r.Handle(5)] = true
			}
		}
	}
	add := func(r *dxf.Record, entity bool) *dwg.Object {
		if skip[r.Type] { // diagnostics: leave record types out
			return nil
		}
		// the table's classic groups (and, from R2010, its embedded content) carry what the separate
		// 2008 round-trip objects repeat: those and their xrecord are left out, as ODA does on write
		if r.Type == "TABLECONTENT" || r.Type == "TABLEGEOMETRY" || isTableRoundTrip(r, omittedTableHelpers) {
			return nil
		}
		o := x.importRecord(r, entity)
		if o == nil {
			warn = append(warn, r.Type)
			return nil
		}
		// types with a fixed number keep it (AutoCAD writes LAYOUT, LWPOLYLINE, XRECORD... that way);
		// the class number is used only for class-only types
		if o.Type == 0 {
			if t, ok := x.classType(r.Type); ok {
				o.Type = t
			}
		}
		if o.Type == 0 {
			warn = append(warn, r.Type+"(type)")
			return nil
		}
		d.Add(o)
		return o
	}

	// TABLES: control objects and their records
	hv := reflect.ValueOf(&x.hdr.Vars).Elem()
	if s := f.Section("TABLES"); s != nil {
		var ctl *dwg.Object
		var table string
		for _, r := range s.Records {
			switch r.Type {
			case "TABLE":
				table, _ = r.Value(2)
				ctl = add(r, false)
				if ctl != nil {
					if tc, ok := ctl.Body.(*dwg.TableControl); ok {
						tc.SetKind(ctl.Type) // which control (decides the special entries)
					}
					if fld, ok := controlField[table]; ok {
						hv.FieldByName(fld).Set(reflect.ValueOf(dwg.Ref{Code: 3, H: ctl.Handle}))
					}
				}
			case "ENDTAB":
				ctl = nil
			default:
				o := add(r, false)
				if o == nil || ctl == nil {
					continue
				}
				tc, ok := ctl.Body.(*dwg.TableControl)
				if !ok {
					continue
				}
				name, _ := r.Value(2)
				if table == "BLOCK_RECORD" {
					setNameField(o, dwgBlockName(name))
				}
				// special records: *MODEL_SPACE, *PAPER_SPACE and BYBLOCK, BYLAYER, in that order (as AutoCAD
				// writes them; AUDIT reports "Special Name Incorrect" otherwise)
				slot := -1
				switch strings.ToUpper(name) {
				case "*MODEL_SPACE", "BYBLOCK":
					slot = 0
				case "*PAPER_SPACE", "BYLAYER":
					slot = 1
				}
				switch {
				case slot >= 0 && slot < len(tc.Special) && tc.Special[slot].H == 0:
					tc.Special[slot] = dwg.Ref{Code: 3, H: o.Handle}
				default:
					tc.Entries = append(tc.Entries, dwg.Ref{Code: 2, H: o.Handle})
				}
			}
		}
	}

	if mleaderApp != 0 {
		x.addAppID(mleaderApp, "ACAD_MLEADERVER")
	}

	// BLOCKS and ENTITIES: entities are attached to their owner (block record or parent entity).
	// Records written by other tools may lack the owner (330) or even the handle (5): like AutoCAD,
	// ENTITIES records then go to *Model_Space (*Paper_Space with 67=1) and BLOCKS records to the
	// block being defined; missing or duplicate handles get fresh ones.
	nextHandle := maxRecordHandle(f) + 1
	for _, sec := range []string{"BLOCKS", "ENTITIES"} {
		s := f.Section(sec)
		if s == nil {
			continue
		}
		var curBlock uint64
		for _, r := range s.Records {
			if r.Type == "ENDSEC" {
				continue
			}
			if h := r.Handle(5); h == 0 || d.ByHandle[h] != nil {
				setHandle(r, strings.ToUpper(strconv.FormatUint(nextHandle, 16)))
				nextHandle++
			}
			_, owner := ownerPos(r)
			if sec == "BLOCKS" && r.Type == "BLOCK" {
				curBlock = owner
				if curBlock == 0 {
					name, _ := r.Value(2)
					curBlock = x.byName["BLOCK_RECORD"][nameKey(name)]
				}
			}
			if owner == 0 {
				owner = curBlock
				if sec == "ENTITIES" {
					owner = x.ms
					if v, ok := r.Value(67); ok && strings.TrimSpace(v) == "1" {
						owner = x.ps
					}
				}
				if owner != 0 {
					setOwner(r, strings.ToUpper(strconv.FormatUint(owner, 16)))
				}
			}
			o := add(r, true)
			if o == nil {
				continue
			}
			if !x.attachEntity(o, r.Type) {
				warn = append(warn, r.Type+"(no owner)")
			}
		}
	}

	// OBJECTS
	if s := f.Section("OBJECTS"); s != nil {
		for i, r := range s.Records {
			o := add(r, false)
			if o == nil {
				continue
			}
			if i == 0 {
				x.hdr.Vars.DictNamedObjects = dwg.Ref{Code: 3, H: o.Handle}
				if dict, ok := o.Body.(*dwg.Dictionary); ok {
					if err := x.importFileDependencies(r); err != nil {
						return nil, nil, err
					}
					for k, name := range dict.Names {
						if fld, ok := rootDictEntries[name]; ok {
							hv.FieldByName(fld).Set(reflect.ValueOf(dwg.Ref{Code: 5, H: dict.Items[k].H}))
						}
					}
				}
			}
		}
	}
	if x.importErr != nil {
		return nil, nil, x.importErr
	}
	x.restoreTableStyleMaps()
	x.finishBlockHeaders()
	x.restoreDuplicateBlockNames()
	fixNullRefs(reflect.ValueOf(&x.hdr.Vars)) // header handles: no code-0 null references either
	x.markSavedByObjectVersion()
	// dictionary entries pointing to objects the DXF did not carry are dropped (AUDIT erases them)
	for _, o := range d.Objects {
		if dict, ok := o.Body.(*dwg.Dictionary); ok {
			names, items := dict.Names[:0:0], dict.Items[:0:0]
			for i, it := range dict.Items {
				if d.ByHandle[it.H] != nil {
					names, items = append(names, dict.Names[i]), append(items, it)
				}
			}
			dict.Names, dict.Items = names, items
		}
	}
	for _, o := range d.Objects {
		if record, ok := o.Body.(symbolTableRecord); ok {
			x.restoreTableXref(record.SymbolTableEntry())
		}
		if bh, ok := o.Body.(*dwg.BlockHeader); ok {
			bh.InsertCounts = bh.InsertCounts[:0] // one non-zero byte per insert (as AutoCAD writes)
			for range bh.Inserts {
				bh.InsertCounts = append(bh.InsertCounts, 1)
			}
			if bh.Layout.H == 0 {
				bh.Layout.Code = 5
			}
		}
	}
	x.finishHeaderRefs()
	x.restoreNativeRecords()

	if len(warn) > 0 {
		counts := map[string]int{}
		for _, w := range warn {
			counts[w]++
		}
		var parts []string
		for k, n := range counts {
			parts = append(parts, fmt.Sprintf("%s×%d", k, n))
		}
		sort.Strings(parts)
		warnings = parts
	}
	preview, err := importPreview(f.Section("THUMBNAILIMAGE"))
	if err != nil {
		return nil, warnings, err
	}
	dwgData, err = x.encodeFile(headerString(f, "$LASTSAVEDBY"), preview)
	return dwgData, warnings, err
}

// DXF names a dependent symbol as xref|symbol. DWG also needs a pointer
// to the external block. Resolve it after all BLOCK definitions are available.
func (x *ctx) restoreTableXref(entry *dwg.TableEntry) {
	if !entry.Xdep {
		return
	}
	name := entry.Name
	for {
		i := strings.LastIndexByte(name, '|')
		if i < 0 {
			return
		}
		name = name[:i]
		h := x.byName["BLOCK_RECORD"][nameKey(name)]
		if o := x.d.ByHandle[h]; o != nil {
			if b, ok := o.Body.(*dwg.BlockHeader); ok && (b.IsXref || b.XrefOverlaid) {
				entry.XrefBlock = dwg.Ref{Code: 5, H: h}
				return
			}
		}
	}
}

func headerString(f *dxf.File, name string) string {
	if s := f.Section("HEADER"); s != nil {
		for _, r := range s.Records {
			if r.Type == name && len(r.Groups) > 0 {
				return r.Groups[0].Value
			}
		}
	}
	return ""
}

func (x *ctx) importClasses(s *dxf.Section) {
	ct := x.d.Classes
	if s == nil {
		return
	}
	for i, r := range s.Records {
		m := dxf.NewReadMapper(r)
		k := dwg.Class{Num: int16(500 + i), ItemClass: 0x1F3}
		var entity bool
		m.Str(1, &k.DXFName)
		m.Str(2, &k.CppName)
		m.Str(3, &k.AppName)
		var flags, count int32
		m.Int32(90, &flags)
		m.Int32(91, &count)
		m.Bool(280, &k.Zombie)
		m.Bool(281, &entity)
		k.ProxyFlags, k.Count = int16(flags), count
		if entity {
			k.ItemClass = 0x1F2
		}
		ct.Classes = append(ct.Classes, k)
	}
	ct.MaxNum = int16(499 + len(ct.Classes))
}

// classType returns the class-based type number for a DXF record name, if the drawing defines it.
func (x *ctx) classType(name string) (int, bool) {
	for i, k := range x.d.Classes.Classes {
		if k.DXFName == name {
			return 500 + i, true
		}
	}
	return 0, false
}

// registerNames records table entry and MLINESTYLE names before any reference is resolved.
func (x *ctx) registerNames(f *dxf.File) {
	if s := f.Section("TABLES"); s != nil {
		table := ""
		for _, r := range s.Records {
			switch r.Type {
			case "TABLE":
				table, _ = r.Value(2)
			case "ENDTAB":
			default:
				h := r.Handle(5)
				if h == 0 {
					h = r.Handle(105)
				}
				if name, ok := r.Value(2); ok && h != 0 {
					if table == "STYLE" {
						flags, _ := r.Value(70)
						if (dxf.Group{Value: flags}).Int()&1 != 0 {
							x.names[h] = name
							continue
						}
					}
					x.addName(table, name, h)
				}
			}
		}
	}
	if s := f.Section("OBJECTS"); s != nil {
		for _, r := range s.Records {
			if r.Type == "MATERIAL" {
				if name, ok := r.Value(1); ok {
					x.addName("MATERIAL", name, r.Handle(5))
				}
			}
			if r.Type == "MLINESTYLE" {
				if name, ok := r.Value(2); ok {
					x.addName("MLINESTYLE", name, r.Handle(5))
				}
			}
		}
	}
}

// Standard names continue to resolve INSERTs while the BLOCKS section loads.
func (x *ctx) restoreDuplicateBlockNames() {
	for h, original := range x.originalBlockNames {
		record := x.d.ByHandle[h]
		if record == nil {
			continue
		}
		b, ok := record.Body.(*dwg.BlockHeader)
		if !ok || b.Name != x.names[h] {
			continue
		}
		b.Name = original
		if begin := x.d.ByHandle[b.Block.H]; begin != nil {
			if block, ok := begin.Body.(*dwg.Block); ok && block.Name == x.names[h] {
				block.Name = original
			}
		}
	}
}

// attachEntity links an imported entity into its owner's lists.
func (x *ctx) attachEntity(o *dwg.Object, typ string) bool {
	owner := x.d.ByHandle[o.Owner.H]
	if owner == nil {
		return false
	}
	if bh, ok := owner.Body.(*dwg.BlockHeader); ok {
		switch typ {
		case "BLOCK":
			bh.Block = dwg.Ref{Code: 3, H: o.Handle}
			if n, ok := entryName(o); ok {
				setNameField(o, dwgBlockName(n))
			}
		case "ENDBLK":
			bh.EndBlk = dwg.Ref{Code: 3, H: o.Handle}
		default:
			bh.Entities = append(bh.Entities, dwg.Ref{Code: 3, H: o.Handle})
		}
		return true
	}
	if owner.Body == nil {
		return false
	}
	v := reflect.ValueOf(owner.Body).Elem()
	if typ == "SEQEND" {
		if f := v.FieldByName("SeqEnd"); f.IsValid() {
			f.Set(reflect.ValueOf(dwg.Ref{Code: 3, H: o.Handle}))
		}
		return true
	}
	for _, name := range []string{"Attribs", "Vertices"} {
		if f := v.FieldByName(name); f.IsValid() {
			f.Set(reflect.Append(f, reflect.ValueOf(dwg.Ref{Code: 3, H: o.Handle})))
			return true
		}
	}
	return false
}

// finishBlockHeaders fills the INSERT back references of each block record.
func (x *ctx) finishBlockHeaders() {
	for _, o := range x.d.Objects {
		if !o.IsEntity || o.Body == nil {
			continue
		}
		f := reflect.ValueOf(o.Body).Elem().FieldByName("BlockHdr")
		if !f.IsValid() {
			continue
		}
		if b := x.d.ByHandle[f.Interface().(dwg.Ref).H]; b != nil {
			if bh, ok := b.Body.(*dwg.BlockHeader); ok && !hasRef(bh.Inserts, o.Handle) {
				bh.Inserts = append(bh.Inserts, dwg.Ref{Code: 4, H: o.Handle})
			}
		}
	}
}

func hasRef(list []dwg.Ref, h uint64) bool {
	for _, r := range list {
		if r.H == h {
			return true
		}
	}
	return false
}

// finishHeaderRefs sets header references DXF does not carry directly.
func (x *ctx) finishHeaderRefs() {
	v := &x.hdr.Vars
	v.BlockRecordModelSpace = dwg.Ref{Code: 5, H: x.ms}
	v.BlockRecordPaperSpace = dwg.Ref{Code: 5, H: x.ps}
	lt := x.byName["LTYPE"]
	v.LtypeByLayer = dwg.Ref{Code: 5, H: lt["BYLAYER"]}
	v.LtypeByBlock = dwg.Ref{Code: 5, H: lt["BYBLOCK"]}
	v.LtypeContinuous = dwg.Ref{Code: 5, H: lt["CONTINUOUS"]}
	var max uint64
	for _, o := range x.d.Objects {
		if o.Handle > max {
			max = o.Handle
		}
	}
	if v.HANDSEED.H <= max {
		v.HANDSEED.H = max + 1
	}
	v.HANDSEED.Code = 0 // the handle seed is a plain value, not a reference (AutoCAD misreads the header otherwise)
}

// filePrefix builds the file header bytes 0x00-0x7F (§4.1) for a version; page addresses are
// filled in by the container writer. The writing application is recorded as that version.
func filePrefix(version string, maint byte) [0x80]byte {
	var p [0x80]byte
	copy(p[:], version)
	p[0x0B] = maint
	p[0x0C] = 3
	app := byte(dwg.VersionCode(version))
	p[0x11], p[0x12] = app, maint // application version / maintenance
	p[0x16], p[0x17] = app, maint // repeated, as AutoCAD writes it
	binary.LittleEndian.PutUint32(p[0x28:], 0x80)
	if version == "AC1032" {
		copy(p[0x34:], []byte{0x02, 0x02, 0, 0, 0xF7, 0, 0, 0, 0xC5, 0, 0, 0, 0xC5, 0, 0, 0})
	}
	return p
}

func (x *ctx) encodeFile(lastSavedBy string, preview *dwg.Preview) ([]byte, error) {
	d := x.d
	v := d.Version
	sort.SliceStable(d.Objects, func(i, j int) bool { return d.Objects[i].Handle < d.Objects[j].Handle })
	objs, handles := d.EncodeObjects()

	now := julianNow()
	hdr := x.hdr
	maint := fileMaint[x.outVersion]
	// R2018 always has the extra size RL; R2010/R2013 only with maintenance > 3 (§9)
	hdr.HasSizeHi = v.R2018 || (v.R2010 && maint > 3)
	if hdr.Vars.TDCREATE.Day == 0 {
		hdr.Vars.TDCREATE = now
	}
	hdr.Vars.TDUPDATE = now

	f := &container.File{Version: x.outVersion, Prefix: filePrefix(x.outVersion, maint)}
	binary.LittleEndian.PutUint16(f.Prefix[0x13:], uint16(d.Codepage))
	copy(f.Header[:], "AcFssFcAJMB\x00")
	binary.LittleEndian.PutUint32(f.Header[0x10:], 0x6C)
	binary.LittleEndian.PutUint32(f.Header[0x14:], 4)
	binary.LittleEndian.PutUint32(f.Header[0x24:], 1)
	binary.LittleEndian.PutUint32(f.Header[0x44:], 0x20)
	binary.LittleEndian.PutUint32(f.Header[0x48:], 0x80)
	binary.LittleEndian.PutUint32(f.Header[0x4C:], 0x40)

	type sec struct {
		name string
		max  int32
		comp int32
		data []byte
	}
	list := []sec{
		{"", 0x7400, 2, nil},
	}
	if x.fileDependencies != nil {
		list = append(list, sec{"AcDb:FileDepList", int32(max(0x80, (len(x.fileDependencies)+127)&^127)), 1, x.fileDependencies})
	}
	var project []byte
	for _, o := range d.Objects {
		if p, ok := o.Body.(*dwg.VBAProject); ok {
			data := p.SectionBytes()
			if project != nil && !bytes.Equal(project, data) {
				return nil, fmt.Errorf("VBA_PROJECT %X: drawing contains different projects for a single section", o.Handle)
			}
			project = data
		}
	}
	if project != nil {
		list = append(list, sec{"AcDb:VBAProject", int32(max(0x400, (len(project)+0x7f)&^0x7f)), 1, project})
	}
	if v.R2013 {
		// solids keep their SAB in the AcDs data store from R2013 on
		var recs []dwg.AcDsRecord
		for _, o := range d.Objects {
			if a, ok := o.Body.(*dwg.Acis); ok && !a.Empty && a.Version == 2 && len(a.Data.File) > 0 {
				recs = append(recs, dwg.AcDsRecord{Handle: o.Handle, Data: a.Data.File, Schema: dwg.AcDsASM})
			}
			if len(o.Thumbnail) != 0 {
				recs = append(recs, dwg.AcDsRecord{Handle: o.Handle, Data: o.Thumbnail, Schema: dwg.AcDsThumbnail})
			}
		}
		if len(recs) > 0 {
			list = append(list, sec{"AcDb:AcDsPrototype_1b", 0x7400, 2, dwg.BuildAcDs(recs)})
		}
	}
	summary := dwg.DefaultSummaryInfo(hdr.Vars.TDCREATE, now)
	summary.LastSavedBy = lastSavedBy
	picture := preview.Encode()
	list = append(list, []sec{
		{"AcDb:AppInfo", 0x300, 1, dwg.DefaultAppInfo("DELTAFlow", "", "DELTAFlow").Encode(d.Text)},
		{"AcDb:Preview", int32(max(0x400, (len(picture)+63)&^63)), 1, picture},
		{"AcDb:SummaryInfo", 0x100, 1, summary.Encode(v, d.Text)},
		{"AcDb:RevHistory", 0x7400, 2, dwg.DefaultRevHistory().Encode()},
		{"AcDb:AcDbObjects", 0x7400, 2, objs},
		{"AcDb:ObjFreeSpace", 0x7400, 2, dwg.DefaultObjFreeSpace(uint64(len(d.Objects)), now).Encode(v)},
		{"AcDb:Template", 0x7400, 2, dwg.DefaultTemplate(v, x.measurement).Encode(v)},
		{"AcDb:Handles", 0x7400, 2, handles},
		{"AcDb:Classes", 0x7400, 2, d.Classes.Encode(v, d.Text)},
		{"AcDb:AuxHeader", 0x7400, 2, dwg.DefaultAuxHeader(x.outVersion, int32(maint), hdr.Vars.TDCREATE, now, hdr.Vars.HANDSEED.H).Encode(v)},
		{"AcDb:Header", 0x7400, 2, hdr.Encode(v, d.Text)},
	}...)
	for i, s := range list {
		id := int32(0)
		if i > 0 {
			id = int32(len(list) - i)
		}
		f.Sections = append(f.Sections, &container.Section{Name: s.name, ID: id, MaxSize: s.max,
			Compressed: s.comp, Unknown: 1, Data: s.data})
	}
	return f.Write(), nil
}

func julianNow() dwg.JulianDate {
	t := time.Now().UTC()
	const unixEpochJD = 2440587.5
	jd := float64(t.UnixMilli())/86400000 + unixEpochJD
	day := int32(jd)
	return dwg.JulianDate{Day: day, Ms: int32((jd - float64(day)) * 86400000)}
}

// setNameField sets the exported Name field of a body, if it has one.
func setNameField(o *dwg.Object, name string) {
	if o.Body == nil {
		return
	}
	if f := reflect.ValueOf(o.Body).Elem().FieldByName("Name"); f.IsValid() && f.Kind() == reflect.String {
		f.SetString(name)
	}
}

// markSavedByObjectVersion attaches the ACAD "AcDbSavedByObjectVersion" xdata that AutoCAD puts on
// objects of classes newer than the file format (visual styles in R2004/R2007 files); without it
// AutoCAD rejects them ("object improperly read").
func (x *ctx) markSavedByObjectVersion() {
	if x.d.Version.R2010 {
		return
	}
	app, ok := x.byName["APPID"]["ACAD"]
	if !ok {
		return
	}
	data := groupsToEED([]dxf.Group{{Code: 1000, Value: "AcDbSavedByObjectVersion"}, {Code: 1070, Value: "0"}}, x.d.Version.R2007, x.d.Text)
	for _, o := range x.d.Objects {
		if _, vs := o.Body.(*dwg.VisualStyle); !vs {
			continue
		}
		has := false
		for _, e := range o.EED {
			if e.App.H == app {
				has = true
			}
		}
		if !has {
			o.EED = append(o.EED, dwg.EED{App: dwg.Ref{Code: 5, H: app}, Data: data})
		}
	}
}

// reserveMLeaderVerApp: pre-R2010 MLEADERSTYLEs must carry the ACAD_MLEADERVER marker xdata (AutoCAD
// rejects the old layout there; ODA attaches it too). When the DXF has MLEADERSTYLEs but no such
// APPID, a handle is reserved for a new one and its name registered (the mapping then attaches
// the xdata). Returns the reserved handle, or 0.
func (x *ctx) reserveMLeaderVerApp(f *dxf.File) uint64 {
	if x.d.Version.R2010 { // every pre-R2010 file: AutoCAD writes the marker when saving R2004 too
		return 0
	}
	if _, ok := x.byName["APPID"]["ACAD_MLEADERVER"]; ok {
		return 0
	}
	var max uint64
	has := false
	for _, s := range f.Sections {
		for _, r := range s.Records {
			if r.Type == "MLEADERSTYLE" || r.Type == "MULTILEADER" {
				has = true
			}
			for _, c := range []int{5, 105} {
				if h := r.Handle(c); h > max {
					max = h
				}
			}
		}
	}
	if !has {
		return 0
	}
	x.addName("APPID", "ACAD_MLEADERVER", max+1)
	return max + 1
}

// addAppID creates an APPID table record and lists it in the APPID table control.
func (x *ctx) addAppID(h uint64, name string) {
	ctl := x.d.ByHandle[x.hdr.Vars.AppIDControl.H]
	o := &dwg.Object{Handle: h, Type: 0x43, XDicMiss: true, Owner: dwg.Ref{Code: 4, H: x.hdr.Vars.AppIDControl.H},
		Body: &dwg.AppID{TableEntry: dwg.TableEntry{Name: name, Flag64: true, XrefBlock: dwg.Ref{Code: 5}}}}
	x.d.Add(o)
	if ctl != nil {
		if tc, ok := ctl.Body.(*dwg.TableControl); ok {
			tc.Entries = append(tc.Entries, dwg.Ref{Code: 2, H: h})
		}
	}
}

// maxRecordHandle returns the largest record handle (5 or 105) in the DXF.
func maxRecordHandle(f *dxf.File) uint64 {
	var max uint64
	for _, sec := range f.Sections {
		for _, r := range sec.Records {
			for _, c := range []int{5, 105} {
				if h := r.Handle(c); h > max {
					max = h
				}
			}
		}
	}
	return max
}

// setHandle sets the record handle (group 5), inserting it first if absent.
func setHandle(r *dxf.Record, value string) {
	for i := range r.Groups {
		if r.Groups[i].Code == 5 {
			r.Groups[i].Value = value
			return
		}
	}
	r.Groups = append([]dxf.Group{{Code: 5, Value: value}}, r.Groups...)
}

// ownerPos returns the index right after the handle and any 102 {...} blocks, where the owner
// (330) belongs, and the owner handle if one is there.
func ownerPos(r *dxf.Record) (int, uint64) {
	i := 0
	if i < len(r.Groups) && r.Groups[i].Code == 5 {
		i++
	}
	for i < len(r.Groups) && r.Groups[i].Code == 102 {
		i++
		for i < len(r.Groups) && r.Groups[i].Code != 102 {
			i++
		}
		i++ // closing "}"
	}
	if i < len(r.Groups) && r.Groups[i].Code == 330 {
		return i, r.Groups[i].Handle()
	}
	return i, 0
}

// setOwner inserts the owner (330) where DXF places it.
func setOwner(r *dxf.Record, value string) {
	at, _ := ownerPos(r)
	r.Groups = append(r.Groups[:at], append([]dxf.Group{{Code: 330, Value: value}}, r.Groups[at:]...)...)
}
