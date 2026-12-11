package dwg

import (
	"bytes"
	"fmt"

	"github.com/LeeBhin/dwgconv/internal/container"
)

// VBAProject keeps the byte count in the object. The project itself lives in
// AcDb:VBAProject, inside an opaque 16-byte prefix and a trailing field (§15).
type VBAProject struct {
	Size                     int32
	Header, Project, Trailer []byte
}

func init() {
	bodyFactory[0x51] = func() Body { return &VBAProject{} }
}

func (p *VBAProject) data(c *codec, o *Object)    { c.BL(&p.Size) }
func (p *VBAProject) handles(c *codec, o *Object) {}

func (p *VBAProject) loadSection(s *container.Section) error {
	if s == nil && p.Size == 0 {
		return nil
	}
	if s == nil || p.Size < 0 || len(s.Data) < 16 || int64(p.Size) > int64(len(s.Data)-16) {
		return fmt.Errorf("project size %d does not fit AcDb:VBAProject", p.Size)
	}
	end := 16 + int(p.Size)
	p.Header, p.Project, p.Trailer = s.Data[:16], s.Data[16:end], s.Data[end:]
	return nil
}

// Defaults used for an ordinary DXF, which carries only the project bytes.
var defaultVBAHeader = [16]byte{9: 0x1c, 12: 0x19}
var defaultVBATrailer = [4]byte{}

func (p *VBAProject) CustomEnvelope() bool {
	return p.Header != nil && (!bytes.Equal(p.Header, defaultVBAHeader[:]) || !bytes.Equal(p.Trailer, defaultVBATrailer[:]))
}

func (p *VBAProject) SectionBytes() []byte {
	header, trailer := p.Header, p.Trailer
	if header == nil {
		header, trailer = defaultVBAHeader[:], defaultVBATrailer[:]
	}
	out := make([]byte, 0, len(header)+len(p.Project)+len(trailer))
	out = append(out, header...)
	out = append(out, p.Project...)
	return append(out, trailer...)
}
