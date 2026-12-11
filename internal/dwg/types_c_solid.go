package dwg

import (
	"bytes"
	"encoding/binary"

	"github.com/LeeBhin/dwgconv/internal/bits"
)

func init() {
	bodyFactory[0x25] = func() Body { return &Acis{} } // REGION
	bodyFactory[0x26] = func() Body { return &Acis{} } // 3DSOLID
	bodyFactory[0x27] = func() Body { return &Acis{} } // BODY
	bodyFactory[0x1F2] = func() Body { return &ProxyEntity{} }
}

// AcisWire is one wire of the wireframe/silhouette data (§20.4.41).
type AcisWire struct {
	Type         byte
	Selection    int32
	Color        int16
	AcisIndex    int32
	Points       [][3]float64
	HasTransform bool
	XAxis, YAxis [3]float64
	ZAxis, Trans [3]float64
	Scale        float64
	ScaleYZ      [2]float64
	HasRotation  bool
	HasReflect   bool
	HasShear     bool
}

func (w *AcisWire) code(c *codec) {
	c.RC(&w.Type)
	c.BL(&w.Selection)
	c.BS(&w.Color)
	c.BL(&w.AcisIndex)
	n := acisCount(c, len(w.Points), 6)
	w.Points = Slice(c, w.Points, n)
	for i := range w.Points {
		c.BD3(&w.Points[i])
	}
	c.B(&w.HasTransform)
	if w.HasTransform {
		c.BD3(&w.XAxis)
		c.BD3(&w.YAxis)
		c.BD3(&w.ZAxis)
		c.BD3(&w.Trans)
		c.BD(&w.Scale)
		if c.R2013 {
			c.BD2(&w.ScaleYZ)
		}
		c.B(&w.HasRotation)
		c.B(&w.HasReflect)
		c.B(&w.HasShear)
	}
}

func cWires(c *codec, ws []AcisWire) []AcisWire {
	n := acisCount(c, len(ws), 8)
	ws = Slice(c, ws, n)
	for i := range ws {
		ws[i].code(c)
	}
	return ws
}

// AcisSilhouette §20.4.41.
type AcisSilhouette struct {
	VPID        int32
	Target      [3]float64
	Dir         [3]float64
	Up          [3]float64
	Perspective bool
	HasWires    bool
	Wires       []AcisWire
}

// AcisData is one ACIS block: version 1 keeps the encrypted SAT blocks as stored,
// version 2 keeps the SAT/SAB file bytes.
type AcisData struct {
	Blocks [][]byte // version 1 (each block as stored, before the 0x9F-c decoding)
	File   []byte   // version 2
}

var sabEnd = []byte("End\x0E\x02of\x0E\x04ACIS\x0D\x04data")
var asmEnd = []byte("End\x0E\x02of\x0E\x03ASM\x0D\x04data") // ASM-based SAB (AutoCAD 2013+, ODA)
var satEnd = []byte("End-of-ACIS-data")

func (a *AcisData) code(c *codec, version int16) {
	if version == 1 {
		if c.w {
			for _, b := range a.Blocks {
				n := int32(len(b))
				c.BL(&n)
				c.wd.Raw(b)
			}
			var zero int32
			c.BL(&zero)
			return
		}
		for {
			var n int32
			c.BL(&n)
			if n == 0 {
				return
			}
			a.Blocks = append(a.Blocks, c.dat.Raw(int(n)))
		}
	}
	// version 2: no length; scan to the end marker (unverified for SAT text).
	if c.w {
		c.wd.Raw(a.File)
		return
	}
	var buf []byte
	for {
		buf = append(buf, c.dat.RC())
		if bytes.HasSuffix(buf, sabEnd) || bytes.HasSuffix(buf, asmEnd) || bytes.HasSuffix(buf, satEnd) {
			a.File = buf
			return
		}
	}
}

// SAT decodes version 1 blocks into SAT text (§20.4.41: chars 0x20..0x7E map to 0x9F-c).
func (a *AcisData) SAT() []byte {
	var out []byte
	for _, b := range a.Blocks {
		for _, ch := range b {
			if ch >= 0x20 && ch <= 0x7E {
				ch = 0x9F - ch
			}
			if ch == '\t' {
				ch = ' '
			}
			out = append(out, ch)
		}
	}
	return out
}

// Acis is the modeler geometry of a REGION, 3DSOLID or BODY (§20.4.41).
type Acis struct {
	Empty, Unknown bool
	Version        int16
	Data           AcisData `conv:"derived"`

	AcisDisplay
	Data2       AcisData
	Unknown2007 int32
	HistoryID   Ref  // DXF 350
	HasHistory  bool `conv:"derived"` // R2013+ can omit a null history reference

	// From R2013 onward the SAB is in AcDs. The entity contains the revision,
	// wireframe, material and visual style information.
	HasRevision bool     `conv:"derived"`
	GUID        [16]byte `conv:"derived"`
}

// AcisDisplay contains the modeler's display data which standard DXF omits.
type AcisDisplay struct {
	Wireframe, PointPresent bool
	Point                   [3]float64
	NumIsolines             int32
	IsolinesPresent         bool
	Wires                   []AcisWire
	Silhouettes             []AcisSilhouette
	Empty2                  bool
	Materials, VisualStyles []ModelerReference
}

// ModelerReference associates a subentity identifier with a material or visual style.
type ModelerReference struct {
	Low, High int32
	Handle    Ref
}

func acisCount(c *codec, length, minBits int) int {
	n := c.BLCount(length)
	if !c.w && (n < 0 || n > c.dat.Remaining()/minBits) {
		panic(bits.ErrOverrun)
	}
	return n
}

func (b *AcisDisplay) wireframe(c *codec) {
	c.B(&b.Wireframe)
	if !b.Wireframe {
		return
	}
	c.B(&b.PointPresent)
	if b.PointPresent {
		c.BD3(&b.Point)
	}
	c.BL(&b.NumIsolines)
	c.B(&b.IsolinesPresent)
	if !b.IsolinesPresent {
		return
	}
	b.Wires = cWires(c, b.Wires)
	n := acisCount(c, len(b.Silhouettes), 10)
	b.Silhouettes = Slice(c, b.Silhouettes, n)
	for i := range b.Silhouettes {
		s := &b.Silhouettes[i]
		c.BL(&s.VPID)
		c.BD3(&s.Target)
		c.BD3(&s.Dir)
		c.BD3(&s.Up)
		c.B(&s.Perspective)
		if c.w && len(s.Wires) != 0 {
			s.HasWires = true
		}
		c.B(&s.HasWires)
		if s.HasWires {
			s.Wires = cWires(c, s.Wires)
		}
	}
}

func modelerRefs(c *codec, refs []ModelerReference) []ModelerReference {
	n := acisCount(c, len(refs), 4)
	refs = Slice(c, refs, n)
	for i := range refs {
		c.BL(&refs[i].Low)
		c.BL(&refs[i].High)
	}
	return refs
}

func (b *Acis) modeler2013(c *codec) {
	// Earlier dwgconv writers used a 140-bit, fixed-width GUID encoding. Read
	// those files and write the standard compressed fields on their next save.
	if !c.w && c.dat.Remaining() == 140 {
		r := *c.dat
		if r.B() == 0 && r.B() == 1 {
			tag := r.RC()
			g := r.Raw(16)
			if tag == 0x40|(g[0]&15) && r.BB() == 2 {
				copy(b.GUID[:], g)
				b.HasRevision = b.GUID != [16]byte{}
				b.Empty2 = true
				*c.dat = r
				return
			}
		}
	}
	if !c.w && c.dat.Remaining() == 1 {
		c.B(&b.Empty)
		return
	}
	b.wireframe(c)
	c.B(&b.Empty2)
	b.Materials = modelerRefs(c, b.Materials)
	c.B(&b.HasRevision)
	// The first three UUID fields use DWG bitlong/bitshort compression.
	le := binary.LittleEndian
	major := int32(le.Uint32(b.GUID[:4]))
	minor1 := int16(le.Uint16(b.GUID[4:6]))
	minor2 := int16(le.Uint16(b.GUID[6:8]))
	c.BL(&major)
	c.BS(&minor1)
	c.BS(&minor2)
	tail := b.GUID[8:]
	c.Raw(&tail, 8)
	if !c.w {
		le.PutUint32(b.GUID[:4], uint32(major))
		le.PutUint16(b.GUID[4:6], uint16(minor1))
		le.PutUint16(b.GUID[6:8], uint16(minor2))
		copy(b.GUID[8:], tail)
	}
	b.VisualStyles = modelerRefs(c, b.VisualStyles)
}

func (b *Acis) data(c *codec, o *Object) {
	if c.R2013 {
		b.modeler2013(c)
		return
	}
	c.B(&b.Empty)
	if !b.Empty {
		c.B(&b.Unknown)
		c.BS(&b.Version)
		b.Data.code(c, b.Version)
		if !c.w && c.dat.Remaining() == 0 {
			return // ODA writes nothing after the SAB (no wireframe block); AutoCAD and ODA read that
		}
		// Wireframe block (§20.4.41). The wire/silhouette lists, the second "ACIS empty" bit and the
		// R2007+ BL are nested in it: ODA writes nothing after "wireframe present" = 0, and AutoCAD
		// rejects an object that has the empty bit with "isolines present" = 0.
		b.wireframe(c)
		if b.Wireframe && b.IsolinesPresent {
			if !c.w && c.dat.Remaining() == 0 {
				return
			}
			c.B(&b.Empty2)
			if !b.Empty2 {
				b.Data2.code(c, b.Version)
			}
			if c.R2007 && (c.w || c.dat.Remaining() != 0) {
				c.BL(&b.Unknown2007)
			}
		}
	}
}

func (b *Acis) handles(c *codec, o *Object) {
	if c.R2013 {
		for i := range b.Materials {
			c.H(&b.Materials[i].Handle)
		}
		for i := range b.VisualStyles {
			c.H(&b.VisualStyles[i].Handle)
		}
		if !c.w {
			b.HasHistory = c.hdl.Remaining() >= 8
		}
		if b.HasHistory || b.HistoryID.H != 0 {
			c.H(&b.HistoryID)
		}
		return
	}
	if c.R2007 && o.Type == 0x26 {
		c.H(&b.HistoryID)
	}
}

// ProxyEntity ACAD_PROXY_ENTITY (§20.4.90). The proxy data bits, string stream bits
// and object handles are kept verbatim.
type ProxyEntity struct {
	ClassID      int32 // 91
	ClassName    string
	DrawingFmt   int32 // 95, before R2018
	Version      int32 // 71, R2018+
	MaintVersion int32 // 97, R2018+
	OrigDXF      bool  // 70
	DataBits     []byte
	NDataBits    int
	StrBits      []byte // R2007+ string stream bits, DXF 311
	NStrBits     int    // DXF 162
	Handles      []Ref
}

// cRawBits reads all remaining bits of r, or writes the stored bits to w.
func cRawBits(c *codec, r *bits.Reader, w *bits.Writer, data *[]byte, n *int) {
	if c.w {
		w.AppendBits(*data, 0, *n)
		return
	}
	var tmp bits.Writer
	*n = r.Remaining()
	for r.Remaining() > 0 {
		tmp.B(r.B())
	}
	*data = append([]byte(nil), tmp.Bytes()...)
}

func (b *ProxyEntity) data(c *codec, o *Object) {
	c.BL(&b.ClassID)
	proxyClassName(c, &b.ClassName)
	if c.R2018 {
		c.BL(&b.Version)
		c.BL(&b.MaintVersion)
	} else {
		c.BL(&b.DrawingFmt)
	}
	c.B(&b.OrigDXF)
	cRawBits(c, c.dat, c.wd, &b.DataBits, &b.NDataBits)
	if c.R2007 && (c.w || c.str != c.dat) {
		cRawBits(c, c.str, c.ws, &b.StrBits, &b.NStrBits)
	}
}

func (b *ProxyEntity) handles(c *codec, o *Object) {
	if c.w {
		for i := range b.Handles {
			c.H(&b.Handles[i])
		}
		return
	}
	for c.hdl.Remaining() >= 8 {
		var r Ref
		c.H(&r)
		b.Handles = append(b.Handles, r)
	}
}
