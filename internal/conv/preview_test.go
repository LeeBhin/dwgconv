package conv

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/container"
	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func TestDrawingPreviewRoundTrip(t *testing.T) {
	for _, alpha := range []uint8{255, 80} {
		im := image.NewNRGBA(image.Rect(0, 0, 1, 2))
		im.SetNRGBA(0, 0, color.NRGBA{R: 0x12, G: 0x34, B: 0x56, A: alpha})
		im.SetNRGBA(0, 1, color.NRGBA{R: 0xab, G: 0xcd, B: 0xef, A: 255})
		var original bytes.Buffer
		if err := png.Encode(&original, im); err != nil {
			t.Fatal(err)
		}
		p := dwg.Preview{Entries: []dwg.PreviewEntry{{Code: 6, Data: original.Bytes()}}}
		d := dwg.NewDocument("AC1032", 30)
		d.File = &container.File{Sections: []*container.Section{{Name: "AcDb:Preview", Data: p.Encode()}}}
		var stream bytes.Buffer
		w := dxf.NewWriter(&stream)
		if err := exportPreview(w, d); err != nil {
			t.Fatal(err)
		}
		w.Str(0, "EOF")
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		f, err := dxf.Parse(&stream)
		if err != nil {
			t.Fatal(err)
		}
		dib, err := importPreview(f.Section("THUMBNAILIMAGE"))
		if err != nil || len(dib.Entries) != 2 || dib.Entries[1].Code != 2 {
			t.Fatalf("preview: %v, %v", dib, err)
		}
		imageData := dib.Entries[1].Data
		header := int(binary.LittleEndian.Uint32(imageData))
		want := []byte{0xef, 0xcd, 0xab, 0, 0x56, 0x34, 0x12, 0} // bottom row first, DWORD-aligned
		if alpha != 255 {
			want[3], want[7] = 255, alpha
		}
		if !bytes.Equal(imageData[header:], want) {
			t.Fatalf("colors: got %x, want %x", imageData[header:], want)
		}
		for _, version := range []string{"R2004", "R2007", "R2010", "R2013", "R2018"} {
			out, _, err := FromDXF(f, version)
			if err != nil {
				t.Fatal(version, err)
			}
			file, err := container.Read(out)
			if err != nil {
				t.Fatal(version, err)
			}
			preview, err := dwg.DecodePreview(file.Section("AcDb:Preview").Data)
			if err != nil || len(preview.Entries) != 2 || !bytes.Equal(preview.Entries[1].Data, imageData) {
				t.Fatalf("%s lost its bitmap: %v", version, err)
			}
			if preview.Base != binary.LittleEndian.Uint32(out[0x0d:]) {
				t.Errorf("%s preview base %#x differs from file header", version, preview.Base)
			}
		}
	}
}
