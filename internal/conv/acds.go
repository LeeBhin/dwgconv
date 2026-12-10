package conv

import (
	"bufio"
	"bytes"
	_ "embed"
	"strconv"
	"strings"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// Binary ACIS data (SAB, modeler version 2) is carried by the ACDSDATA section, as AutoCAD 2013+
// and ODA write it: the entity keeps 290 and a GUID (2), and an ACDSRECORD of the ASM_Data schema
// holds the bytes under the entity's handle (320). SAT text (version 1) stays inline as 1/3 groups.

// acdsSchemaDXF is the fixed schema part of the section (ODA's, group per line).
//
//go:embed acdsdata_schema.dxf
var acdsSchemaDXF []byte

// exportAcds writes binary modeler data and object thumbnails in their respective schemas.
func (x *ctx) exportAcds(w *dxf.Writer) {
	for _, o := range x.d.Objects {
		if len(o.Thumbnail) != 0 {
			x.acdsOut = append(x.acdsOut, dwg.AcDsRecord{Handle: o.Handle, Data: o.Thumbnail, Schema: dwg.AcDsThumbnail})
		}
	}
	if len(x.acdsOut) == 0 {
		return
	}
	w.Str(0, "SECTION")
	w.Str(2, "ACDSDATA")
	sc := bufio.NewScanner(bytes.NewReader(acdsSchemaDXF))
	for sc.Scan() {
		code, _ := strconv.Atoi(strings.TrimSpace(sc.Text()))
		if !sc.Scan() {
			break
		}
		w.Group(dxf.Group{Code: code, Value: sc.Text()})
	}
	for _, r := range x.acdsOut {
		field := "ASM_Data"
		if r.Schema == dwg.AcDsThumbnail {
			field = "Thumbnail_Data"
		}
		w.Str(0, "ACDSRECORD")
		w.Int(90, int64(r.Schema))
		w.Str(2, "AcDbDs::ID")
		w.Int(280, 10)
		w.Handle(320, r.Handle)
		w.Str(2, field)
		w.Int(280, 15)
		w.Int(94, int64(len(r.Data)))
		w.Binary(310, r.Data)
	}
	w.Str(0, "ENDSEC")
}

// importAcds collects binary properties of each object, regardless of property order.
func (x *ctx) importAcds(f *dxf.File) {
	x.asm = map[uint64][]byte{}
	x.thumbnails = map[uint64][]byte{}
	s := f.Section("ACDSDATA")
	if s == nil {
		return
	}
	for _, r := range s.Records {
		if r.Type != "ACDSRECORD" {
			continue
		}
		h := r.Handle(320)
		if h == 0 {
			continue
		}
		var field string
		for _, g := range r.Groups {
			switch g.Code {
			case 2:
				field = g.Value
			case 310:
				switch field {
				case "ASM_Data":
					x.asm[h] = append(x.asm[h], dxf.DecodeBinary(g.Value)...)
				case "Thumbnail_Data":
					x.thumbnails[h] = append(x.thumbnails[h], dxf.DecodeBinary(g.Value)...)
				}
			}
		}
	}
}
