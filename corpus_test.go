package dwgconv

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeeBhin/dwgconv/internal/container"
	"github.com/LeeBhin/dwgconv/internal/dwg"
)

// DWGCONV_CORPUS is a platform-separated list of local files or directories.
// Exercise the public converters and compare every original object in the
// same output version. No drawing or conversion output is written to disk.
func TestLocalCorpusRoundTrip(t *testing.T) {
	roots := filepath.SplitList(os.Getenv("DWGCONV_CORPUS"))
	if len(roots) == 0 {
		t.Skip("set DWGCONV_CORPUS to one or more local drawing directories")
	}
	count := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".dwg") {
				return nil
			}
			count++
			t.Run(filepath.Base(path), func(t *testing.T) { checkDrawingRoundTrip(t, path) })
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if count == 0 {
		t.Fatal("no DWG files in DWGCONV_CORPUS")
	}
}

func checkDrawingRoundTrip(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	decode := func(raw []byte) *dwg.Document {
		f, err := container.Read(raw)
		if err != nil {
			t.Fatal(err)
		}
		d, err := dwg.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	src := decode(raw)
	var stream bytes.Buffer
	if err := DWGToDXF(bytes.NewReader(raw), &stream); err != nil {
		t.Fatal(err)
	}
	version := map[string]string{"AC1018": "R2004", "AC1021": "R2007", "AC1024": "R2010", "AC1027": "R2013", "AC1032": "R2018"}[src.File.Version]
	rebuilt, skipped, err := DXFToDWG(&stream, version)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("conversion: %v, skipped: %v", err, skipped)
	}
	dst := decode(rebuilt)
	for _, o := range src.Objects {
		r := dst.ByHandle[o.Handle]
		if o.DecodeErr != nil || r == nil || r.DecodeErr != nil || r.IsEntity != o.IsEntity ||
			o.TypeName(src.Classes.Classes) != r.TypeName(dst.Classes.Classes) || r.Owner.H != o.Owner.H {
			t.Fatalf("object %X (%s): missing, unreadable or changed owner/type", o.Handle, o.TypeName(src.Classes.Classes))
		}
	}
}
