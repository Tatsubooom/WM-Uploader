package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTempFiles(t *testing.T) {
	t.Setenv("LocalAppData", t.TempDir()) // os.UserCacheDir on Windows
	t.Setenv("XDG_CACHE_HOME", os.Getenv("LocalAppData"))
	var tf tempFiles
	mk := func() string {
		d, err := tf.newDir()
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "a.m4a"), []byte("x"), 0o644)
		return d
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

	chapters := mk() // a video cut into two songs
	tf.own(chapters, "v1", []string{"1", "2"})
	single := mk()
	tf.own(single, "v2", []string{"3"})
	failed := mk()
	tf.own(failed, "v3", nil) // nothing usable: deleted at once
	if exists(failed) {
		t.Errorf("folder of a failed download kept")
	}

	if k := tf.release("1"); len(k) != 0 || !exists(chapters) {
		t.Errorf("deleted while a song still uses it: %v", k)
	}
	if k := tf.release("2", "unknown"); len(k) != 1 || k[0] != "v1" || exists(chapters) {
		t.Errorf("release = %v, exists = %v", k, exists(chapters))
	}
	if k := tf.release("2"); len(k) != 0 {
		t.Errorf("released twice: %v", k)
	}
	root := filepath.Dir(single)
	tf.removeAll()
	if exists(root) {
		t.Errorf("removeAll left %s", root)
	}

	// a folder of a process that is gone is removed at start; ours stays
	base, _ := tempBase()
	stale, mine := filepath.Join(base, "999999999"), filepath.Join(base, filepath.Base(root))
	os.MkdirAll(stale, 0o755)
	os.MkdirAll(mine, 0o755)
	removeStale()
	if exists(stale) || !exists(mine) {
		t.Errorf("removeStale: stale %v, mine %v", exists(stale), exists(mine))
	}
}
