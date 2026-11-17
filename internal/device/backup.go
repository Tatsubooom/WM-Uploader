package device

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Backups live on the PC:
//
//	<BackupRoot>/<serial>/snapshots/<timestamp>/   every non-OMA file of OMGAUDIO + manifest.tsv
//	<BackupRoot>/<serial>/oma/<pool name>          OMA files, copied once per (path,size,mtime)
//
// OMA files are large and never modified in place by this app, so they are pooled
// instead of being copied for every snapshot.

// BackupRoot returns the default backup directory.
func BackupRoot() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		if base, err = os.UserConfigDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(base, "WM-Uploader", "backup"), nil
}

func isAudio(rel string) bool {
	top := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
	return strings.HasPrefix(strings.ToUpper(top), "10F") && strings.EqualFold(filepath.Ext(rel), ".oma")
}

func skipDir(rel string) bool {
	return strings.EqualFold(rel, ".wmu_tmp")
}

type omaEntry struct {
	Rel   string
	Size  int64
	MTime int64
	Pool  string
}

func poolName(rel string, size, mtime int64) string {
	return fmt.Sprintf("%s_%d_%d", strings.ReplaceAll(filepath.ToSlash(rel), "/", "_"), size, mtime)
}

// Backup snapshots the device's OMGAUDIO folder and returns the snapshot directory.
func Backup(d *Device, root string) (string, error) {
	base := filepath.Join(root, d.ID())
	snap := filepath.Join(base, "snapshots", time.Now().Format("20060102_150405"))
	pool := filepath.Join(base, "oma")
	for _, p := range []string{snap, pool} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			return "", err
		}
	}
	var entries []omaEntry
	err := filepath.WalkDir(d.OMG(), func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(d.OMG(), p)
		if de.IsDir() {
			if skipDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		st, err := de.Info()
		if err != nil {
			return err
		}
		if isAudio(rel) {
			e := omaEntry{Rel: rel, Size: st.Size(), MTime: st.ModTime().Unix()}
			e.Pool = poolName(rel, e.Size, e.MTime)
			dst := filepath.Join(pool, e.Pool)
			if pst, err := os.Stat(dst); err != nil || pst.Size() != e.Size {
				if err := copyFile(p, dst, st.ModTime()); err != nil {
					return err
				}
			}
			entries = append(entries, e)
			return nil
		}
		return copyFile(p, filepath.Join(snap, "files", rel), st.ModTime())
	})
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	if err := writeManifest(filepath.Join(snap, "manifest.tsv"), entries); err != nil {
		return "", err
	}
	return snap, nil
}

func writeManifest(p string, es []omaEntry) error {
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, e := range es {
		fmt.Fprintf(w, "%s\t%d\t%d\t%s\n", filepath.ToSlash(e.Rel), e.Size, e.MTime, e.Pool)
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func readManifest(p string) ([]omaEntry, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var out []omaEntry
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("manifest: bad line %q", line)
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		mt, _ := strconv.ParseInt(f[2], 10, 64)
		out = append(out, omaEntry{Rel: filepath.FromSlash(f[0]), Size: size, MTime: mt, Pool: f[3]})
	}
	return out, nil
}

// Snapshots lists snapshot names (newest last).
func Snapshots(d *Device, root string) ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(root, d.ID(), "snapshots"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// Restore puts the device's OMGAUDIO folder back to the given snapshot.
func Restore(d *Device, root, name string) error {
	base := filepath.Join(root, d.ID())
	snap := filepath.Join(base, "snapshots", name)
	entries, err := readManifest(filepath.Join(snap, "manifest.tsv"))
	if err != nil {
		return err
	}
	// 1. everything we need must exist before touching the device
	for _, e := range entries {
		if st, err := os.Stat(filepath.Join(base, "oma", e.Pool)); err != nil || st.Size() != e.Size {
			return fmt.Errorf("restore: pooled OMA missing for %s", e.Rel)
		}
	}
	want := map[string]omaEntry{}
	for _, e := range entries {
		want[strings.ToUpper(e.Rel)] = e
	}
	// 2. DB and other small files
	files := filepath.Join(snap, "files")
	err = filepath.WalkDir(files, func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(files, p)
		st, _ := de.Info()
		return copyFile(p, filepath.Join(d.OMG(), rel), st.ModTime())
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// 3. remove OMA files that were not in the snapshot, fix changed ones
	err = filepath.WalkDir(d.OMG(), func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(d.OMG(), p)
		if !isAudio(rel) {
			return nil
		}
		e, ok := want[strings.ToUpper(rel)]
		if !ok {
			return os.Remove(p)
		}
		st, _ := de.Info()
		if st.Size() == e.Size && st.ModTime().Unix() == e.MTime {
			delete(want, strings.ToUpper(rel))
		}
		return nil
	})
	if err != nil {
		return err
	}
	// 4. copy back missing / changed OMA files
	for _, e := range want {
		if err := copyFile(filepath.Join(base, "oma", e.Pool), filepath.Join(d.OMG(), e.Rel), time.Unix(e.MTime, 0)); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string, mtime time.Time) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, mtime, mtime)
}
