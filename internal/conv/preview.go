package conv

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image/color"
	"image/png"
	"strconv"
	"strings"

	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

// A DXF drawing thumbnail is a DIB without the 14-byte BMP file header.
// Recent DWGs also store PNG previews. Convert those to an uncompressed DIB
// that readers can display without relying on an out-of-band image format.
func exportPreview(w *dxf.Writer, d *dwg.Document) error {
	s := d.File.Section("AcDb:Preview")
	if s == nil {
		return nil
	}
	p, err := dwg.DecodePreview(s.Data)
	if err != nil {
		return err
	}
	for _, e := range p.Entries {
		data := e.Data
		switch e.Code {
		case 2, 3: // DIB or WMF
		case 6:
			data, err = pngToDIB(data)
			if err != nil {
				return fmt.Errorf("drawing preview: %w", err)
			}
		default:
			continue
		}
		if len(data) == 0 {
			continue
		}
		w.Str(0, "SECTION")
		w.Str(2, "THUMBNAILIMAGE")
		w.Int(90, int64(len(data)))
		w.Binary(310, data)
		w.Str(0, "ENDSEC")
		break
	}
	return nil
}

func pngToDIB(data []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// Bound the allocation before expanding an embedded, compressed thumbnail.
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16*1024*1024/cfg.Height {
		return nil, fmt.Errorf("oversize PNG thumbnail %dx%d", cfg.Width, cfg.Height)
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	opaque := false
	if src, ok := im.(interface{ Opaque() bool }); ok {
		opaque = src.Opaque()
	}
	header, channels := 40, 3
	if !opaque {
		header, channels = 108, 4 // BITMAPV4HEADER with explicit RGBA masks
	}
	row := (channels*cfg.Width + 3) &^ 3
	pixels := row * cfg.Height
	dib := make([]byte, header+pixels)
	le := binary.LittleEndian
	le.PutUint32(dib, uint32(header))
	le.PutUint32(dib[4:], uint32(cfg.Width))
	le.PutUint32(dib[8:], uint32(cfg.Height))
	le.PutUint16(dib[12:], 1)
	le.PutUint16(dib[14:], uint16(channels*8))
	le.PutUint32(dib[20:], uint32(pixels))
	if !opaque {
		le.PutUint32(dib[16:], 3) // BI_BITFIELDS
		for i, mask := range []uint32{0xff0000, 0xff00, 0xff, 0xff000000} {
			le.PutUint32(dib[40+i*4:], mask)
		}
		le.PutUint32(dib[56:], 0x73524742) // LCS_sRGB
	}
	for y := 0; y < cfg.Height; y++ {
		line := dib[header+(cfg.Height-1-y)*row:]
		for x := 0; x < cfg.Width; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			i := channels * x
			line[i], line[i+1], line[i+2] = c.B, c.G, c.R
			if !opaque {
				line[i+3] = c.A
			}
		}
	}
	return dib, nil
}

func importPreview(s *dxf.Section) (*dwg.Preview, error) {
	p := dwg.DefaultPreview()
	if s == nil {
		return p, nil
	}
	var data []byte
	var size int64
	for _, g := range s.Groups {
		switch g.Code {
		case 90:
			n, err := strconv.ParseInt(strings.TrimSpace(g.Value), 10, 32)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("THUMBNAILIMAGE: invalid size %q", g.Value)
			}
			size = n
		case 310:
			chunk, err := hex.DecodeString(strings.TrimSpace(g.Value))
			if err != nil {
				return nil, fmt.Errorf("THUMBNAILIMAGE: %w", err)
			}
			data = append(data, chunk...)
		}
	}
	if int64(len(data)) != size {
		return nil, fmt.Errorf("THUMBNAILIMAGE: expected %d bytes, got %d", size, len(data))
	}
	if len(data) == 0 {
		return p, nil
	}
	code := byte(2)
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		code = 6
	case bytes.HasPrefix(data, []byte{0xd7, 0xcd, 0xc6, 0x9a}), bytes.HasPrefix(data, []byte{1, 0, 9, 0}), bytes.HasPrefix(data, []byte{2, 0, 9, 0}):
		code = 3
	}
	p.Entries = []dwg.PreviewEntry{{Code: 1, Data: make([]byte, 80)}, {Code: code, Data: data}}
	return p, nil
}
