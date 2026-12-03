package main

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// Downloads made in the GUI are temporary: each one goes into a folder of its own under
// %LOCALAPPDATA%\WM-Uploader\downloads\<process ID>, which is deleted when all of its songs are
// transferred or removed from the queue, when the download is cancelled or fails, and when the app
// closes. Folders left behind by an app that did not close normally are deleted at the next start.
type tempFiles struct {
	mu   sync.Mutex
	root string
	n    int
	dirs map[string]*tempDir // queue item ID -> its download folder
}

type tempDir struct {
	path string
	key  string // the download request's key (the search result)
	refs int    // queue items still using it
}

func tempBase() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "WM-Uploader", "downloads"), nil
}

// newDir makes an empty folder for one download.
func (t *tempFiles) newDir() (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.root == "" {
		base, err := tempBase()
		if err != nil {
			return "", err
		}
		t.root = filepath.Join(base, strconv.Itoa(os.Getpid()))
	}
	t.n++
	dir := filepath.Join(t.root, strconv.Itoa(t.n))
	os.RemoveAll(dir)
	return dir, os.MkdirAll(dir, 0o755)
}

// own records the queue items made from the download key in dir; the folder is deleted right away
// when there are none.
func (t *tempFiles) own(dir, key string, itemIDs []string) {
	if len(itemIDs) == 0 {
		os.RemoveAll(dir)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dirs == nil {
		t.dirs = map[string]*tempDir{}
	}
	d := &tempDir{path: dir, key: key, refs: len(itemIDs)}
	for _, id := range itemIDs {
		t.dirs[id] = d
	}
}

// release tells that the queue items no longer need their files (transferred or removed from the
// queue); a download folder is deleted when none of its items is left. It returns the keys of the
// downloads deleted.
func (t *tempFiles) release(itemIDs ...string) (keys []string) {
	var del []string
	t.mu.Lock()
	for _, id := range itemIDs {
		d, ok := t.dirs[id]
		if !ok {
			continue
		}
		delete(t.dirs, id)
		if d.refs--; d.refs == 0 {
			del = append(del, d.path)
			keys = append(keys, d.key)
		}
	}
	t.mu.Unlock()
	for _, p := range del {
		os.RemoveAll(p)
	}
	return keys
}

// removeAll deletes every download of this run (when the app closes).
func (t *tempFiles) removeAll() {
	t.mu.Lock()
	root := t.root
	t.dirs = nil
	t.mu.Unlock()
	if root != "" {
		os.RemoveAll(root)
	}
}

// removeStale deletes the folders of earlier runs whose process is gone (the app crashed or was
// killed before it could clean up).
func removeStale() {
	base, err := tempBase()
	if err != nil {
		return
	}
	es, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, e := range es {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() || pid == os.Getpid() || processAlive(pid) {
			continue
		}
		os.RemoveAll(filepath.Join(base, e.Name()))
	}
}

// processAlive reports whether a process with the ID runs. On Windows FindProcess opens the
// process and fails when there is none (elsewhere it always succeeds: nothing is deleted).
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	p.Release()
	return true
}
