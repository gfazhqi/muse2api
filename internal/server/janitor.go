package server

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"muse2api/internal/model"
	"muse2api/internal/storage"
)

// orphanMediaGrace keeps freshly written but not yet indexed files alive. A
// generated clip can sit on disk for a few seconds before RecordMedia links it
// to its task; anything older than this that the index never saw is garbage.
const orphanMediaGrace = 24 * time.Hour

// janitorStartupDelay lets the reconcilers that run while the store opens
// finish before the first sweep, so a restart never prunes media that a task is
// still recording.
const janitorStartupDelay = 2 * time.Minute

// mediaJanitor keeps data/media and the task history bounded. Every limit is
// opt-in through the environment, so an unconfigured deployment behaves exactly
// like upstream and never deletes a file.
type mediaJanitor struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newMediaJanitor() *mediaJanitor {
	ctx, cancel := context.WithCancel(context.Background())
	return &mediaJanitor{ctx: ctx, cancel: cancel}
}

func (s *Server) janitorEnabled() bool {
	return s.cfg.MediaRetention > 0 || s.cfg.MediaDirMaxBytes > 0 || s.cfg.TaskRetention > 0
}

func (s *Server) janitorWorker() {
	defer s.janitor.wg.Done()
	if !s.janitorEnabled() {
		return
	}
	interval := s.cfg.JanitorInterval
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	timer := time.NewTimer(janitorStartupDelay)
	defer timer.Stop()
	for {
		select {
		case <-s.janitor.ctx.Done():
			return
		case <-timer.C:
		}
		s.runJanitorPass()
		timer.Reset(interval)
	}
}

type mediaFile struct {
	name string
	size int64
	mod  int64
}

// prunableMediaExt are the only names the janitor ever deletes. A media
// directory can also hold operator files (notes, .gitkeep, exported backups);
// those are counted as present but never pruned, because an unindexed leftover
// sweep must not decide unrelated files are garbage.
var prunableMediaExt = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
	".mp4":  true,
}

func prunableMedia(name string) bool {
	return prunableMediaExt[strings.ToLower(filepath.Ext(name))]
}

// runJanitorPass prunes in four ordered steps: by age, unindexed leftovers, by
// byte budget, then the index rows and the task history. Order matters: the
// budget pass works on whatever the age pass left behind, so retention always
// wins.
//
// The pass fails closed. When the media index cannot be read, every file looks
// unindexed and the orphan sweep would delete a healthy library, so the whole
// pass is skipped instead.
func (s *Server) runJanitorPass() {
	dir := s.cfg.MediaDir()
	rows, err := s.store.MediaRows()
	if err != nil {
		s.log.Warn("媒体清理跳过：索引读取失败", "error", err)
		return
	}
	index := make(map[string]storage.MediaRow, len(rows))
	for _, row := range rows {
		index[row.Name] = row
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.log.Warn("媒体清理无法读取目录", "error", err, "dir", dir)
		return
	}
	present := map[string]bool{}
	files := make([]mediaFile, 0, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !safeMediaName(entry.Name()) {
			continue
		}
		// Present is every regular file (so its index row is not treated as
		// vanished); prunable is only the media we generated ourselves.
		present[entry.Name()] = true
		if !prunableMedia(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, mediaFile{name: entry.Name(), size: info.Size(), mod: info.ModTime().Unix()})
	}

	var removedFiles int
	var freedBytes int64
	var prunedRows []string
	removeFile := func(f mediaFile) bool {
		if err := os.Remove(filepath.Join(dir, f.name)); err != nil {
			s.log.Warn("媒体文件删除失败", "error", err, "name", f.name)
			return false
		}
		removedFiles++
		freedBytes += f.size
		if _, ok := index[f.name]; ok {
			prunedRows = append(prunedRows, f.name)
		}
		return true
	}

	now := time.Now()
	if s.cfg.MediaRetention > 0 {
		cutoff := now.Add(-s.cfg.MediaRetention).Unix()
		kept := make([]mediaFile, 0, len(files))
		for _, f := range files {
			if f.mod < cutoff && removeFile(f) {
				continue
			}
			kept = append(kept, f)
		}
		files = kept
	}

	// Files the index never saw are leftovers from failed or partial tasks.
	// They are only removed once the grace window passed, so a running
	// generation keeps its output while it is still being recorded.
	orphanCutoff := now.Add(-orphanMediaGrace).Unix()
	kept := make([]mediaFile, 0, len(files))
	for _, f := range files {
		if _, indexed := index[f.name]; !indexed && f.mod < orphanCutoff && removeFile(f) {
			continue
		}
		kept = append(kept, f)
	}
	files = kept

	if s.cfg.MediaDirMaxBytes > 0 {
		var total int64
		for _, f := range files {
			total += f.size
		}
		if total > s.cfg.MediaDirMaxBytes {
			sort.Slice(files, func(i, j int) bool { return files[i].mod < files[j].mod })
			kept = make([]mediaFile, 0, len(files))
			for _, f := range files {
				if total > s.cfg.MediaDirMaxBytes && removeFile(f) {
					total -= f.size
					continue
				}
				kept = append(kept, f)
			}
			files = kept
		}
	}

	// Index rows whose file vanished (manual delete, failed restore, full disk)
	// would otherwise keep reporting media that cannot be served.
	for name := range index {
		if !present[name] {
			prunedRows = append(prunedRows, name)
		}
	}
	if len(prunedRows) > 0 {
		s.store.DeleteMediaRecords(prunedRows)
	}

	prunedTasks := 0
	if s.cfg.TaskRetention > 0 {
		prunedTasks = s.store.PruneTasksBefore(now.Add(-s.cfg.TaskRetention).Unix())
	}

	if removedFiles > 0 || len(prunedRows) > 0 || prunedTasks > 0 {
		s.log.Info("媒体清理完成", "files", removedFiles, "bytes", freedBytes, "rows", len(prunedRows), "tasks", prunedTasks)
		s.store.AddEvent(model.Event{Level: "info", Type: "media.prune", Message: "媒体与任务历史清理完成"})
	}
}
