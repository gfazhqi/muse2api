package storage

import (
	"strings"

	"muse2api/internal/model"
)

// MediaRow mirrors one row of the media index. The janitor prunes by age and by
// byte budget from this table instead of trusting filesystem-only state.
type MediaRow struct {
	Name      string
	Bytes     int64
	CreatedAt int64
}

func (s *Store) MediaRows() ([]MediaRow, error) {
	rows, err := s.db.Query(`SELECT name, bytes, created_at FROM media`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MediaRow, 0)
	for rows.Next() {
		var r MediaRow
		if rows.Scan(&r.Name, &r.Bytes, &r.CreatedAt) == nil {
			out = append(out, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteMediaRecords drops index rows in one transaction. Missing rows are not
// an error: the janitor also cleans rows whose file already vanished.
func (s *Store) DeleteMediaRecords(names []string) int {
	if len(names) == 0 {
		return 0
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0
	}
	defer func() { _ = tx.Rollback() }()
	deleted := 0
	for _, name := range names {
		res, err := tx.Exec(`DELETE FROM media WHERE name = ?`, name)
		if err != nil {
			return 0
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0
	}
	return deleted
}

// PruneTasksBefore deletes finished task history older than cutoff. Queued and
// running tasks are never touched, so a slow generation cannot lose its row.
func (s *Store) PruneTasksBefore(cutoff int64) int {
	res, err := s.db.Exec(`DELETE FROM tasks WHERE created_at < ? AND status IN (?, ?, ?)`,
		cutoff, string(model.TaskSucceeded), string(model.TaskFailed), string(model.TaskCancelled))
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return int(n)
}

// AccountIdentities maps an identity fingerprint to the account that already
// owns it, so a bulk import can skip sessions that are already in the pool
// instead of duplicating them on every re-import.
func (s *Store) AccountIdentities(names []string) map[string]string {
	out := map[string]string{}
	for _, listed := range s.ListAccounts() {
		full, err := s.GetAccount(listed.ID)
		if err != nil {
			continue
		}
		if key := IdentityKey(full.Cookies, names); key != "" {
			out[key] = full.ID
		}
	}
	return out
}

// IdentityKey renders the cookies that decide which upstream account a gateway
// connection belongs to. It returns "" when any of them is missing, because
// such a credential cannot be told apart from every other incomplete one.
func IdentityKey(cookies map[string]string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	parts := make([]string, 0, len(names))
	for _, name := range names {
		value := cookies[name]
		if value == "" {
			return ""
		}
		parts = append(parts, name+"="+value)
	}
	return strings.Join(parts, "\x00")
}
