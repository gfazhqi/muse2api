package server

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"muse2api/internal/config"
	"muse2api/internal/model"
	"muse2api/internal/storage"
)

func janitorTestServer(t *testing.T, cfg config.Config) (*Server, *storage.Store) {
	t.Helper()
	if cfg.Home == "" {
		cfg.Home = t.TempDir()
	}
	if cfg.CredentialKey == nil {
		cfg.CredentialKey = []byte("01234567890123456789012345678901")
	}
	if cfg.SessionTTL == 0 {
		cfg.SessionTTL = time.Hour
	}
	if cfg.Concurrency == 0 {
		cfg.Concurrency = 1
	}
	if cfg.QueueSize == 0 {
		cfg.QueueSize = 4
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(cfg.DataDir(), cfg.CredentialKey, false)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, store, &fakeDriver{}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	t.Cleanup(s.Close)
	return s, store
}

func writeMedia(t *testing.T, dir, name string, size int, age time.Duration) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Add(-age)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func mediaNames(t *testing.T, store *storage.Store) map[string]bool {
	t.Helper()
	rows, err := store.MediaRows()
	if err != nil {
		t.Fatalf("MediaRows: %v", err)
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		out[row.Name] = true
	}
	return out
}

// TestJanitorDisabledIsNoop guards the upstream-compatible default: with every
// limit unset a pass must not touch a single file or row.
func TestJanitorDisabledIsNoop(t *testing.T) {
	s, store := janitorTestServer(t, config.Config{})
	if s.janitorEnabled() {
		t.Fatal("janitor must stay off when no limit is configured")
	}
	dir := s.cfg.MediaDir()
	old := writeMedia(t, dir, "old.jpg", 128, 30*24*time.Hour)
	if err := store.RecordMedia("old.jpg", "", "image", "image/jpeg", 128); err != nil {
		t.Fatal(err)
	}
	s.runJanitorPass()
	if !exists(old) {
		t.Fatal("disabled janitor deleted a file")
	}
	if !mediaNames(t, store)["old.jpg"] {
		t.Fatal("disabled janitor pruned an index row")
	}
}

// TestJanitorPrunesByAgeOrphansAndVanishedRows walks the ordered passes with an
// explicit retention window.
func TestJanitorPrunesByAgeOrphansAndVanishedRows(t *testing.T) {
	s, store := janitorTestServer(t, config.Config{MediaRetention: 48 * time.Hour, JanitorInterval: time.Minute})
	dir := s.cfg.MediaDir()

	aged := writeMedia(t, dir, "aged.jpg", 100, 72*time.Hour)
	fresh := writeMedia(t, dir, "fresh.jpg", 100, time.Hour)
	orphan := writeMedia(t, dir, "orphan.jpg", 40, 48*time.Hour)
	babyOrphan := writeMedia(t, dir, "baby-orphan.jpg", 40, time.Hour)
	junk := writeMedia(t, dir, "notes.txt", 10, 72*time.Hour)

	for _, name := range []string{"aged.jpg", "fresh.jpg", "baby-orphan.jpg"} {
		if err := store.RecordMedia(name, "", "image", "image/jpeg", 100); err != nil {
			t.Fatal(err)
		}
	}
	// A row whose file is already gone must not survive the pass.
	if err := store.RecordMedia("ghost.jpg", "", "image", "image/jpeg", 10); err != nil {
		t.Fatal(err)
	}

	s.runJanitorPass()

	if exists(aged) {
		t.Fatal("aged media survived retention")
	}
	if !exists(fresh) {
		t.Fatal("fresh media was deleted")
	}
	if exists(orphan) {
		t.Fatal("old unindexed leftover survived the orphan sweep")
	}
	if !exists(babyOrphan) {
		t.Fatal("unindexed file inside the grace window was deleted")
	}
	if !exists(junk) {
		t.Fatal("non-media name was deleted")
	}
	names := mediaNames(t, store)
	if names["aged.jpg"] || names["ghost.jpg"] {
		t.Fatalf("stale index rows survived: %v", names)
	}
	if !names["fresh.jpg"] || !names["baby-orphan.jpg"] {
		t.Fatalf("live index rows were pruned: %v", names)
	}
}

// TestJanitorBudgetDropsOldestFirst pins the byte budget: over-budget libraries
// shed the oldest files until they fit, never the newest ones.
func TestJanitorBudgetDropsOldestFirst(t *testing.T) {
	s, store := janitorTestServer(t, config.Config{MediaDirMaxBytes: 250, JanitorInterval: time.Minute})
	dir := s.cfg.MediaDir()
	oldest := writeMedia(t, dir, "1-old.jpg", 100, 30*time.Hour)
	middle := writeMedia(t, dir, "2-mid.jpg", 100, 20*time.Hour)
	newest := writeMedia(t, dir, "3-new.jpg", 100, 10*time.Hour)
	for _, name := range []string{"1-old.jpg", "2-mid.jpg", "3-new.jpg"} {
		if err := store.RecordMedia(name, "", "image", "image/jpeg", 100); err != nil {
			t.Fatal(err)
		}
	}
	s.runJanitorPass()
	if exists(oldest) {
		t.Fatal("oldest file survived the byte budget")
	}
	if !exists(middle) || !exists(newest) {
		t.Fatal("budget pass deleted the wrong files")
	}
	if got := len(mediaNames(t, store)); got != 2 {
		t.Fatalf("index rows = %d, want 2", got)
	}
}

// TestJanitorPrunesFinishedTasks covers the task-history half of the pass.
func TestJanitorPrunesFinishedTasks(t *testing.T) {
	s, store := janitorTestServer(t, config.Config{TaskRetention: time.Hour, JanitorInterval: time.Minute})
	backdated := time.Now().Add(-48 * time.Hour).Unix()
	finish := func(status model.TaskStatus) string {
		t.Helper()
		task, err := store.CreateTask("chat", "p", "p", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.UpdateTask(task.ID, func(got *model.Task) error {
			got.Status = model.TaskRunning
			got.CreatedAt = backdated
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if status == model.TaskRunning {
			return task.ID
		}
		if _, err := store.UpdateTask(task.ID, func(got *model.Task) error {
			got.Status = status
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	done := finish(model.TaskSucceeded)
	running := finish(model.TaskRunning)

	s.runJanitorPass()
	if _, err := store.GetTask(done); err == nil {
		t.Fatal("finished task older than retention survived")
	}
	if _, err := store.GetTask(running); err != nil {
		t.Fatalf("running task was pruned: %v", err)
	}
}
