package omg

import (
	"os"
	"path/filepath"
	"time"
)

// The mount log (A_WM/AFMNTLOG.DAT) tells the player that the database is consistent: it holds the
// modification times of 01TREE01.DAT ("BasicTree") and 04CNTINF.DAT ("ContentFringe"). If the log
// is missing or the times differ, the player starts in "Simple Mode" (observed on the NW-S706F).

const (
	FileMountLog    = "AFMNTLOG.DAT"
	FileTreeChgLog  = "07GTCHLG.DAT"
	mountLogSize    = 0x10C0
	mountLogTimes   = 0x40 // DTBL element: two 8-byte BCD times
	mountLogFuncs   = 0xD0 // MLBL elements, 0x10 bytes each, function n at index n-1
	mountLogNumFunc = 0xFF
)

// Functions marked by the PC (1 Kana, 3 ActivityLog, 4 LatestTrans); 5 and 6 belong to the player.
var pcFunctions = []int{1, 3, 4}

// Trees whose write time SonicStage records in 07GTCHLG.DAT.
var changeLogTrees = []int{0x02, 0x03, 0x04, 0x36}

// BCDTime encodes t as century, year, month, day, hour, minute, second, 0 (BCD, local time).
func BCDTime(t time.Time) [8]byte {
	t = t.Local()
	v := []int{t.Year() / 100, t.Year() % 100, int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second()}
	var b [8]byte
	for i, n := range v {
		b[i] = byte(n/10<<4 | n%10)
	}
	return b
}

func emptyMountLog() []byte {
	v := awmVersion
	t := Table{Magic: "AFML", Version: &v, Classes: []Class{
		{Magic: "DTBL", Size: 0x80, Elements: [][]byte{make([]byte, 0x80)}},
		{Magic: "MLBL", Size: 0x10, Elements: func() [][]byte {
			e := make([][]byte, mountLogNumFunc)
			for i := range e {
				e[i] = make([]byte, 0x10)
			}
			return e
		}()},
	}}
	return t.Encode()
}

// stamp sets a file's modification time and returns the time read back from the file system.
func stamp(p string, t time.Time) (time.Time, error) {
	if err := os.Chtimes(p, t, t); err != nil {
		return time.Time{}, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return time.Time{}, err
	}
	return st.ModTime(), nil
}

// WriteMountLog stamps 01TREE01.DAT and 04CNTINF.DAT with now (rounded down to 2 s, as FAT stores
// it), writes their times into A_WM/AFMNTLOG.DAT, and rewrites 07GTCHLG.DAT.
// It must be the very last write of a database update.
func WriteMountLog(dir string, now time.Time) error {
	t := time.Unix(now.Unix()/2*2, 0)
	treeTime, err := stamp(existingName(dir, treeFile(0x01)), t)
	if err != nil {
		return err
	}
	cntTime, err := stamp(existingName(dir, FileCNTINF), t)
	if err != nil {
		return err
	}

	// 07GTCHLG.DAT: tree ID, 6 zeros, BCD time of the tree file
	c := Class{Magic: "BFCL", Size: 0x10}
	for _, id := range changeLogTrees {
		p := existingName(dir, treeFile(id))
		if _, err := os.Stat(p); err != nil {
			continue
		}
		mt, err := stamp(p, t)
		if err != nil {
			return err
		}
		e := make([]byte, 0x10)
		be.PutUint16(e, uint16(id))
		bt := BCDTime(mt)
		copy(e[8:], bt[:])
		c.Elements = append(c.Elements, e)
	}
	chg := Table{Magic: "GTCL", Classes: []Class{c}}
	if err := writeSync(existingName(dir, FileTreeChgLog), chg.Encode()); err != nil {
		return err
	}

	awm := existingName(dir, DirAWM)
	if err := os.MkdirAll(awm, 0o755); err != nil {
		return err
	}
	logPath := existingName(awm, FileMountLog)
	log, err := os.ReadFile(logPath)
	if err != nil || len(log) != mountLogSize || string(log[:4]) != "AFML" || string(log[0x30:0x34]) != "DTBL" {
		log = emptyMountLog() // keep an existing log so the player's own elements (5, 6) survive
	}
	tb, cb := BCDTime(treeTime), BCDTime(cntTime)
	copy(log[mountLogTimes:], tb[:])
	copy(log[mountLogTimes+8:], cb[:])
	for _, f := range pcFunctions {
		e := log[mountLogFuncs+(f-1)*0x10:]
		e[0], e[1] = 1, 0 // processed, version 1.0
		copy(e[2:8], make([]byte, 6))
		copy(e[8:16], tb[:])
	}
	return writeSync(filepath.Clean(logPath), log)
}
