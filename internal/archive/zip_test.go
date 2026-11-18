package archive

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

func TestExtract(t *testing.T) {
	tmp := t.TempDir()
	zp := filepath.Join(tmp, "Artist - Album.zip")
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	sjis, _ := japanese.ShiftJIS.NewEncoder().String("曲/02 二曲目.mp3")
	for _, e := range []struct {
		name    string
		nonUTF8 bool
	}{{"Artist - Album - 01 One.flac", false}, {sjis, true}, {"cover.jpg", false}, {"readme.txt", false}, {"__MACOSX/._x.mp3", false}} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, NonUTF8: e.nonUTF8, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("data"))
	}
	zw.Close()
	f.Close()

	dir, audio, err := Extract(zp, filepath.Join(tmp, "out"))
	if err != nil {
		t.Fatal(err)
	}
	if len(audio) != 2 {
		t.Fatalf("audio = %v", audio)
	}
	for _, p := range []string{"Artist - Album - 01 One.flac", filepath.Join("曲", "02 二曲目.mp3"), "cover.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "readme.txt")); err == nil {
		t.Errorf("readme.txt should be skipped")
	}
	// second run reuses the files
	if _, again, err := Extract(zp, filepath.Join(tmp, "out")); err != nil || len(again) != 2 {
		t.Fatalf("again: %v %v", again, err)
	}
}

func TestSafeRel(t *testing.T) {
	for _, bad := range []string{"../x.mp3", "a/../../x.mp3", "/etc/x.mp3", `C:\x.mp3`, `..\x.mp3`} {
		if _, err := safeRel(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if r, err := safeRel("a/b.mp3"); err != nil || r != filepath.Join("a", "b.mp3") {
		t.Errorf("a/b.mp3 -> %q %v", r, err)
	}
}
