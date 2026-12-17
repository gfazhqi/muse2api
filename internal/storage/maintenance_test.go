package storage

import (
	"testing"
	"time"

	"muse2api/internal/model"
)

// TestPruneTasksBeforeKeepsLiveRows pins the fail-safe: only finished history
// disappears, queued and running rows stay so a slow generation cannot lose its
// task record.
func TestPruneTasksBeforeKeepsLiveRows(t *testing.T) {
	s, err := openTest(t, t.TempDir(), testKey(), false)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour).Unix()
	backdate := func(id string) {
		t.Helper()
		if _, err := s.db.Exec(`UPDATE tasks SET created_at = ? WHERE id = ?`, cutoff-3600, id); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(status model.TaskStatus) string {
		t.Helper()
		task, err := s.CreateTask("chat", "p", "p", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpdateTask(task.ID, func(got *model.Task) error {
			got.Status = model.TaskRunning
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if status != model.TaskRunning {
			if _, err := s.UpdateTask(task.ID, func(got *model.Task) error { got.Status = status; return nil }); err != nil {
				t.Fatal(err)
			}
		}
		backdate(task.ID)
		return task.ID
	}
	done := mk(model.TaskSucceeded)
	failed := mk(model.TaskFailed)
	queued := mk(model.TaskQueued)
	running := mk(model.TaskRunning)

	if pruned := s.PruneTasksBefore(cutoff); pruned != 2 {
		t.Fatalf("pruned = %d, want 2", pruned)
	}
	for _, id := range []string{done, failed} {
		if _, err := s.GetTask(id); err == nil {
			t.Fatalf("finished task %s survived", id)
		}
	}
	for _, id := range []string{queued, running} {
		if _, err := s.GetTask(id); err != nil {
			t.Fatalf("live task %s was pruned: %v", id, err)
		}
	}
}

// TestDeleteMediaRecordsIsIdempotent checks the janitor can re-run over the
// same names after a crash without an error path.
func TestDeleteMediaRecordsIsIdempotent(t *testing.T) {
	s, err := openTest(t, t.TempDir(), testKey(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.jpg", "b.jpg"} {
		if err := s.RecordMedia(name, "", "image", "image/jpeg", 10); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.DeleteMediaRecords([]string{"a.jpg", "missing.jpg"}); got != 1 {
		t.Fatalf("deleted = %d, want 1", got)
	}
	if got := s.DeleteMediaRecords([]string{"a.jpg"}); got != 0 {
		t.Fatalf("second delete = %d, want 0", got)
	}
	rows, err := s.MediaRows()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "b.jpg" {
		t.Fatalf("rows = %v", rows)
	}
}

// TestIdentityKeyRequiresEveryCookie locks the dedupe contract used by the
// bulk import: a credential missing an essential cookie has no identity and is
// never matched against an existing account.
func TestIdentityKeyRequiresEveryCookie(t *testing.T) {
	names := []string{"hatch_sess", "hatch_vml"}
	full := map[string]string{"hatch_sess": "s", "hatch_vml": "v", "extra": "x"}
	if IdentityKey(full, names) == "" {
		t.Fatal("complete credential produced an empty identity")
	}
	if IdentityKey(full, names) != IdentityKey(map[string]string{"hatch_sess": "s", "hatch_vml": "v"}, names) {
		t.Fatal("identity changed with unrelated cookies")
	}
	if IdentityKey(map[string]string{"hatch_sess": "s"}, names) != "" {
		t.Fatal("incomplete credential must have no identity")
	}
	if IdentityKey(full, nil) != "" {
		t.Fatal("empty name list must have no identity")
	}
}

// TestAccountIdentitiesIndexesPool pins that AccountIdentities returns the
// identity of every account already stored.
func TestAccountIdentitiesIndexesPool(t *testing.T) {
	s, err := openTest(t, t.TempDir(), testKey(), false)
	if err != nil {
		t.Fatal(err)
	}
	cookies := map[string]string{"hatch_sess": "s1", "hatch_vml": "v1"}
	account, err := s.AddAccount("one", cookies, nil)
	if err != nil {
		t.Fatal(err)
	}
	index := s.AccountIdentities([]string{"hatch_sess", "hatch_vml"})
	if index[IdentityKey(cookies, []string{"hatch_sess", "hatch_vml"})] != account.ID {
		t.Fatalf("pool index = %v", index)
	}
}

// TestSessOnlyCookiesAcceptsFreshAccounts pins the fork knob used for farmed
// accounts: with SessOnlyCookies a jar that only has hatch_sess is complete,
// while the default deployment keeps rejecting it.
func TestSessOnlyCookiesAcceptsFreshAccounts(t *testing.T) {
	fresh := map[string]string{"hatch_sess": "s"}
	strict, err := OpenWithOptions(t.TempDir(), Options{CredentialKey: testKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = strict.Close() }()
	account, err := strict.AddAccount("strict", fresh, nil)
	if err != nil {
		t.Fatal(err)
	}
	if account.EssentialOK {
		t.Fatal("default deployment must reject a sess-only account")
	}

	relaxed, err := OpenWithOptions(t.TempDir(), Options{CredentialKey: testKey(), SessOnlyCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = relaxed.Close() }()
	account, err = relaxed.AddAccount("relaxed", fresh, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !account.EssentialOK {
		t.Fatal("SessOnlyCookies must accept a hatch_sess-only account")
	}
	empty, err := relaxed.AddAccount("empty", map[string]string{"datr": "x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty.EssentialOK {
		t.Fatal("a jar without hatch_sess must never be complete")
	}
}
