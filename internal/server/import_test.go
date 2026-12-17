package server

import (
	"encoding/json"
	"net/http"
	"testing"
)

func importBody(label string, skip bool) string {
	body := map[string]any{"label": label, "cookie_header": "hatch_sess=s; hatch_vml=v; hatch_native_auth_device=d"}
	if skip {
		body["skip_existing"] = true
	}
	raw, _ := json.Marshal(body)
	return string(raw)
}

// TestImportDefaultStillAddsDuplicates pins the upstream contract: a plain
// POST /admin/accounts always inserts, so the browser extension keeps working.
func TestImportDefaultStillAddsDuplicates(t *testing.T) {
	s, h := testServer(t, &fakeDriver{})
	cookie := adminLogin(t, h)
	before := len(s.store.ListAccounts())
	rec := adminRequest(h, "POST", "/admin/accounts", importBody("again", false), cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("import %d %s", rec.Code, rec.Body.String())
	}
	if got := len(s.store.ListAccounts()); got != before+1 {
		t.Fatalf("accounts = %d, want %d", got, before+1)
	}
}

// TestImportSkipExistingIsIdempotent covers the farm path: re-running the same
// JSONL import reports the duplicate and leaves the pool size alone.
func TestImportSkipExistingIsIdempotent(t *testing.T) {
	s, h := testServer(t, &fakeDriver{})
	cookie := adminLogin(t, h)
	before := len(s.store.ListAccounts())
	rec := adminRequest(h, "POST", "/admin/accounts", importBody("dup", true), cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("import %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Count        int `json:"count"`
		SkippedCount int `json:"skipped_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 0 || out.SkippedCount != 1 {
		t.Fatalf("count=%d skipped=%d, want 0/1", out.Count, out.SkippedCount)
	}
	if got := len(s.store.ListAccounts()); got != before {
		t.Fatalf("accounts = %d, want %d", got, before)
	}
	// A brand new jar with the same skip flag must still be inserted.
	rec = adminRequest(h, "POST", "/admin/accounts", `{"label":"fresh","skip_existing":true,"cookie_header":"hatch_sess=new; hatch_vml=new2"}`, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("fresh import %d %s", rec.Code, rec.Body.String())
	}
	if got := len(s.store.ListAccounts()); got != before+1 {
		t.Fatalf("accounts = %d, want %d", got, before+1)
	}
}
