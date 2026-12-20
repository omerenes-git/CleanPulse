package disk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cleanpulse/internal/safety"
)

// DiskSnapshot persists directory sizes for historical "why did my disk fill up" diffs.
type DiskSnapshot struct {
	ID        string           `json:"id"`
	Root      string           `json:"root"`
	Timestamp string           `json:"timestamp"`
	TotalSize int64            `json:"totalSize"`
	FileCount int64            `json:"fileCount"`
	Dirs      map[string]int64 `json:"dirs"`
}

// SnapshotMeta is a lightweight summary for listing snapshots.
type SnapshotMeta struct {
	ID        string `json:"id"`
	Root      string `json:"root"`
	Timestamp string `json:"timestamp"`
	TotalSize int64  `json:"totalSize"`
	FileCount int64  `json:"fileCount"`
}

// DirDelta compares a directory's size across two snapshots.
type DirDelta struct {
	Path    string `json:"path"`
	OldSize int64  `json:"oldSize"`
	NewSize int64  `json:"newSize"`
	Delta   int64  `json:"delta"`
}

// SnapshotDiff summarizes total and per-directory changes between two snapshots.
type SnapshotDiff struct {
	Older      SnapshotMeta `json:"older"`
	Newer      SnapshotMeta `json:"newer"`
	TotalDelta int64        `json:"totalDelta"`
	Grown      []DirDelta   `json:"grown"`
	Shrunk     []DirDelta   `json:"shrunk"`
}

func collectDirsForSnapshot(root *TreeNode, maxDepth int, out map[string]int64) {
	if root == nil || !root.IsDir {
		return
	}
	out[root.Path] = root.Size
	if maxDepth <= 0 {
		return
	}
	for _, ch := range root.Children {
		if ch.IsDir && ch.Size >= 1024*1024 { // store dirs >= 1 MB for compact snapshots
			collectDirsForSnapshot(ch, maxDepth-1, out)
		}
	}
}

// SaveSnapshot stores a compact directory-size snapshot of res into snapshotsDir.
func SaveSnapshot(snapshotsDir string, res *AnalysisResult) (*SnapshotMeta, error) {
	if res == nil || res.Tree == nil {
		return nil, errors.New("boş analiz sonucu")
	}
	if err := os.MkdirAll(snapshotsDir, 0o755); err != nil {
		return nil, err
	}
	dirs := make(map[string]int64, 128)
	collectDirsForSnapshot(res.Tree, 3, dirs)

	// Cap at top 400 largest directories
	if len(dirs) > 400 {
		type kv struct {
			k string
			v int64
		}
		all := make([]kv, 0, len(dirs))
		for k, v := range dirs {
			all = append(all, kv{k, v})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v })
		capped := make(map[string]int64, 400)
		for _, it := range all[:400] {
			capped[it.k] = it.v
		}
		dirs = capped
	}

	now := time.Now()
	id := fmt.Sprintf("snap-%s", now.Format("20060102-150405.000"))
	snap := DiskSnapshot{
		ID:        id,
		Root:      res.Root,
		Timestamp: now.Format(time.RFC3339),
		TotalSize: res.TotalSize,
		FileCount: res.FileCount,
		Dirs:      dirs,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	outPath := filepath.Join(snapshotsDir, id+".json")
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return nil, err
	}

	pruneSnapshotsForRoot(snapshotsDir, res.Root, 20)

	return &SnapshotMeta{
		ID:        snap.ID,
		Root:      snap.Root,
		Timestamp: snap.Timestamp,
		TotalSize: snap.TotalSize,
		FileCount: snap.FileCount,
	}, nil
}

func pruneSnapshotsForRoot(dir, root string, keep int) {
	normRoot := safety.NormalizePath(root)
	metas := ListSnapshots(dir)
	count := 0
	for _, m := range metas {
		if safety.NormalizePath(m.Root) == normRoot {
			count++
			if count > keep {
				_ = os.Remove(filepath.Join(dir, m.ID+".json"))
			}
		}
	}
}

// ListSnapshots returns all saved snapshots newest first.
func ListSnapshots(snapshotsDir string) []SnapshotMeta {
	entries, err := os.ReadDir(snapshotsDir)
	if err != nil {
		return []SnapshotMeta{}
	}
	var out []SnapshotMeta
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(snapshotsDir, e.Name()))
		if err != nil {
			continue
		}
		var snap DiskSnapshot
		if json.Unmarshal(raw, &snap) != nil || snap.ID == "" {
			continue
		}
		out = append(out, SnapshotMeta{
			ID:        snap.ID,
			Root:      snap.Root,
			Timestamp: snap.Timestamp,
			TotalSize: snap.TotalSize,
			FileCount: snap.FileCount,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Timestamp > out[j].Timestamp
	})
	if out == nil {
		out = []SnapshotMeta{}
	}
	return out
}

func loadSnapshot(snapshotsDir, id string) (*DiskSnapshot, error) {
	clean := filepath.Base(strings.TrimSpace(id))
	if clean == "" || clean == "." || clean != id || strings.ContainsAny(clean, `/\`) {
		return nil, errors.New("geçersiz anlık görüntü kimliği")
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".json") {
		clean += ".json"
	}
	raw, err := os.ReadFile(filepath.Join(snapshotsDir, clean))
	if err != nil {
		return nil, err
	}
	var snap DiskSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// DeleteSnapshot removes a snapshot file safely (with path-traversal protection).
func DeleteSnapshot(snapshotsDir, id string) error {
	clean := filepath.Base(strings.TrimSpace(id))
	if clean == "" || clean == "." || clean != id || strings.ContainsAny(clean, `/\`) {
		return errors.New("geçersiz anlık görüntü kimliği")
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".json") {
		clean += ".json"
	}
	return os.Remove(filepath.Join(snapshotsDir, clean))
}

// DiffSnapshots compares two saved snapshots and returns top grown and shrunk directories.
func DiffSnapshots(snapshotsDir, olderID, newerID string) (*SnapshotDiff, error) {
	older, err := loadSnapshot(snapshotsDir, olderID)
	if err != nil {
		return nil, err
	}
	newer, err := loadSnapshot(snapshotsDir, newerID)
	if err != nil {
		return nil, err
	}

	allPaths := make(map[string]bool, len(older.Dirs)+len(newer.Dirs))
	for p := range older.Dirs {
		allPaths[p] = true
	}
	for p := range newer.Dirs {
		allPaths[p] = true
	}

	var grown, shrunk []DirDelta
	for p := range allPaths {
		oldSz := older.Dirs[p]
		newSz := newer.Dirs[p]
		delta := newSz - oldSz
		if delta == 0 {
			continue
		}
		dd := DirDelta{Path: p, OldSize: oldSz, NewSize: newSz, Delta: delta}
		if delta > 0 {
			grown = append(grown, dd)
		} else {
			shrunk = append(shrunk, dd)
		}
	}

	sort.Slice(grown, func(i, j int) bool { return grown[i].Delta > grown[j].Delta })
	sort.Slice(shrunk, func(i, j int) bool { return shrunk[i].Delta < shrunk[j].Delta })

	if len(grown) > 60 {
		grown = grown[:60]
	}
	if len(shrunk) > 60 {
		shrunk = shrunk[:60]
	}
	if grown == nil {
		grown = []DirDelta{}
	}
	if shrunk == nil {
		shrunk = []DirDelta{}
	}

	return &SnapshotDiff{
		Older: SnapshotMeta{
			ID:        older.ID,
			Root:      older.Root,
			Timestamp: older.Timestamp,
			TotalSize: older.TotalSize,
			FileCount: older.FileCount,
		},
		Newer: SnapshotMeta{
			ID:        newer.ID,
			Root:      newer.Root,
			Timestamp: newer.Timestamp,
			TotalSize: newer.TotalSize,
			FileCount: newer.FileCount,
		},
		TotalDelta: newer.TotalSize - older.TotalSize,
		Grown:      grown,
		Shrunk:     shrunk,
	}, nil
}
