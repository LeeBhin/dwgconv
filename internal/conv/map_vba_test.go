package conv

import (
	"bytes"
	"encoding/hex"
	"strconv"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/container"
	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func TestVBAProjectSectionRoundTrip(t *testing.T) {
	payload := bytes.Repeat([]byte{0x41, 0, 0xff}, 92)
	for _, version := range []string{"R2004", "R2007", "R2013", "R2018"} {
		t.Run(version, func(t *testing.T) {
			f, err := dxf.Parse(bytes.NewReader(templateDXF))
			if err != nil {
				t.Fatal(err)
			}
			record := &dxf.Record{Type: "VBA_PROJECT", Groups: []dxf.Group{{Code: 5, Value: "FF80"}, {Code: 330, Value: "C"}, {Code: 100, Value: "AcDbVbaProject"},
				{Code: 90, Value: strconv.Itoa(len(payload))}, {Code: 310, Value: hex.EncodeToString(payload[:127])},
				{Code: 310, Value: hex.EncodeToString(payload[127:254])}, {Code: 310, Value: hex.EncodeToString(payload[254:])}}}
			objects := f.Section("OBJECTS")
			objects.Records = append(objects.Records, record)
			read := func(f *dxf.File) *dwg.Document {
				data, _, err := FromDXF(f, version)
				if err != nil {
					t.Fatal(err)
				}
				file, err := container.Read(data)
				if err != nil {
					t.Fatal(err)
				}
				d, err := dwg.Decode(file)
				if err != nil {
					t.Fatal(err)
				}
				return d
			}
			src := read(f)
			p := src.ByHandle[0xff80].Body.(*dwg.VBAProject)
			if !bytes.Equal(p.Project, payload) || p.CustomEnvelope() {
				t.Fatal("standard DXF project differs")
			}
			// A third-party writer may use a different (opaque) prefix and trailer.
			p.Header[12] ^= 0x55
			p.Trailer[3] = 0xe1
			var out bytes.Buffer
			if err = ToDXF(src, &out); err != nil {
				t.Fatal(err)
			}
			back, err := dxf.Parse(&out)
			if err != nil {
				t.Fatal(err)
			}
			dst := read(back)
			if !bytes.Equal(src.File.Section("AcDb:VBAProject").Data, dst.File.Section("AcDb:VBAProject").Data) {
				t.Fatal("native project section changed")
			}
			record.Groups[3].Value = "42"
			if _, _, err := FromDXF(f, version); err == nil {
				t.Fatal("accepted a project with an incorrect byte count")
			}
		})
	}
}
