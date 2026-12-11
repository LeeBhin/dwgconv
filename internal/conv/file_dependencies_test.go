package conv

import (
	"bytes"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/container"
	"github.com/LeeBhin/dwgconv/internal/dwg"
	"github.com/LeeBhin/dwgconv/internal/dxf"
)

func TestFileDependenciesKeepNativeDataAndConvertItsEncoding(t *testing.T) {
	src := dwg.NewDocument("AC1018", 40)
	list := &dwg.FileDepList{Features: []string{"Acad:Text"}, Files: []dwg.FileDep{{FullName: "symbols.shx", FoundPath: "도면", RefCount: 2, AffectsGraphics: 1}}, Tail: []byte{0, 0, 0}}
	raw := list.Encode(src.Version, src.Text)
	src.File = &container.File{Sections: []*container.Section{{Name: "AcDb:FileDepList", Data: raw}}}
	var out bytes.Buffer
	w := dxf.NewWriter(&out)
	(&ctx{d: src}).exportFileDependencies(w)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	r := &dxf.Record{Groups: parseGroups(out.String())}
	for _, v := range []string{"AC1018", "AC1032"} {
		x := &ctx{d: dwg.NewDocument(v, 40)}
		if err := x.importFileDependencies(r); err != nil {
			t.Fatal(err)
		}
		if v == "AC1018" && !bytes.Equal(raw, x.fileDependencies) {
			t.Fatal("dependency section bytes changed")
		}
		d, err := dwg.DecodeFileDepList(x.fileDependencies, x.d.Version, x.d.Text)
		if err != nil || len(d.Files) != 1 || d.Files[0] != list.Files[0] || len(d.Features) != 1 || d.Features[0] != list.Features[0] {
			t.Fatalf("dependency entries changed: %+v, %v", d, err)
		}
	}
	r.Groups = r.Groups[:len(r.Groups)-1]
	if err := (&ctx{d: src}).importFileDependencies(r); err == nil {
		t.Fatal("truncated group accepted")
	}
}
