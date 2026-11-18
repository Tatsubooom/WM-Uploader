// Package archive extracts purchased albums (Bandcamp / BOOTH zips) so they can be transferred.
package archive

import (
	"archive/zip"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// Exts are the files taken from an archive: audio and cover pictures.
var Exts = map[string]bool{
	".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".wav": true, ".aif": true, ".aiff": true,
	".ogg": true, ".opus": true, ".wma": true, ".alac": true, ".mp4": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
}

// name decodes an entry name: UTF-8 when flagged or valid, otherwise Shift_JIS (zips made on Japanese Windows).
func name(f *zip.File) string {
	if f.NonUTF8 || !utf8.ValidString(f.Name) {
		if s, err := japanese.ShiftJIS.NewDecoder().String(f.Name); err == nil {
			return s
		}
	}
	return f.Name
}

// safeRel cleans an entry path and rejects absolute paths and "..".
func safeRel(p string) (string, error) {
	p = strings.ReplaceAll(p, `\`, "/")
	c := filepath.Clean(filepath.FromSlash(p))
	if filepath.IsAbs(c) || filepath.VolumeName(c) != "" || strings.HasPrefix(c, string(filepath.Separator)) || c == ".." || strings.HasPrefix(c, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("不正なパス: %s", p)
	}
	return c, nil
}

// Extract unpacks the audio files and pictures of zipPath into a folder under destRoot named after
// the zip (plus a short hash, so different zips with the same name do not mix). Files already
// extracted are kept. It returns the folder and the extracted audio files, sorted.
func Extract(zipPath, destRoot string) (dir string, audio []string, err error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", nil, fmt.Errorf("zip を開けません: %w", err)
	}
	defer zr.Close()
	abs, _ := filepath.Abs(zipPath)
	h := sha1.Sum([]byte(strings.ToLower(abs)))
	base := strings.TrimSuffix(filepath.Base(zipPath), filepath.Ext(zipPath))
	dir = filepath.Join(destRoot, base+"_"+hex.EncodeToString(h[:3]))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel, err := safeRel(name(f))
		if err != nil {
			return "", nil, err
		}
		if strings.HasPrefix(filepath.Base(rel), "._") || strings.Contains(rel, "__MACOSX") {
			continue // macOS metadata
		}
		ext := strings.ToLower(filepath.Ext(rel))
		if !Exts[ext] {
			continue
		}
		dst := filepath.Join(dir, rel)
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
			audio = append(audio, dst)
		}
		if st, err := os.Stat(dst); err == nil && st.Size() == int64(f.UncompressedSize64) {
			continue
		}
		if err := extractOne(f, dst); err != nil {
			return "", nil, err
		}
	}
	if len(audio) == 0 {
		return "", nil, errors.New("zip に音声ファイルがありません")
	}
	sort.Strings(audio)
	return dir, audio, nil
}

func extractOne(f *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := dst + ".part"
	w, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		w.Close()
		os.Remove(tmp)
		return fmt.Errorf("%s の展開に失敗しました: %w", filepath.Base(dst), err)
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
