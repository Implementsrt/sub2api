package personalusage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SessionSearch is request-scoped. Owner prevents desktop metadata from being
// used to search another user's requests, including in an administrator view.
type SessionSearch struct {
	Owner int64
	Query string
	IDs   []string
}
type searchContextKey struct{}

func WithSessionSearch(ctx context.Context, search SessionSearch) context.Context {
	return context.WithValue(ctx, searchContextKey{}, search)
}
func SessionSearchFrom(ctx context.Context) (SessionSearch, bool) {
	v, ok := ctx.Value(searchContextKey{}).(SessionSearch)
	return v, ok
}
func SearchCacheKey(ctx context.Context) string {
	v, ok := SessionSearchFrom(ctx)
	if !ok {
		return ""
	}
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return ":session:" + hex.EncodeToString(h[:])
}

// Search reads identifiers and title metadata only. ResolveDetails applies the
// same precedence and alias rules as the displayed name, including renames.
func (r *TitleResolver) Search(ctx context.Context, query string) ([]string, error) {
	ids := map[string]bool{}
	add := func(id string) {
		if validTitleID(id) {
			ids[id] = true
		}
	}
	if r.CodexHome != "" {
		readJSONLines(ctx, filepath.Join(r.CodexHome, "session_index.jsonl"), func(line []byte) {
			var row struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(line, &row) == nil {
				add(row.ID)
			}
		})
	}
	for _, source := range []struct{ home, file, sql string }{
		{r.CodexHome, "state_5.sqlite", "SELECT id FROM threads"},
		{r.AntigravityHome, "conversation_summaries.db", "SELECT conversation_id FROM conversation_summaries"},
	} {
		if source.home == "" {
			continue
		}
		db, err := openTitleDatabase(filepath.Join(source.home, source.file))
		if err != nil {
			continue
		}
		rows, err := db.QueryContext(ctx, source.sql)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					add(id)
				}
			}
			rows.Close()
		}
		db.Close()
	}
	for _, home := range r.ClaudeDesktopHomes {
		if home == "" {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(home, "claude-code-sessions", "*", "*", "local_*.json"))
		for _, path := range paths {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var row struct {
				SessionID    string   `json:"sessionId"`
				CLISessionID string   `json:"cliSessionId"`
				Previous     []string `json:"previousCliSessionIds"`
			}
			info, err := os.Stat(path)
			if err != nil || info.Size() > 1<<20 {
				continue
			}
			b, err := os.ReadFile(path)
			if err == nil && json.Unmarshal(b, &row) == nil && filepath.Base(path) == row.SessionID+".json" {
				add(row.SessionID)
				add(strings.TrimPrefix(row.SessionID, "local_"))
				add(row.CLISessionID)
				for _, id := range row.Previous {
					add(id)
				}
			}
		}
	}
	if r.ClaudeHome != "" {
		paths, _ := filepath.Glob(filepath.Join(r.ClaudeHome, "projects", "*", "*.jsonl"))
		for _, path := range paths {
			add(strings.TrimSuffix(filepath.Base(path), ".jsonl"))
		}
	}
	all := make([]string, 0, len(ids))
	for id := range ids {
		all = append(all, id)
	}
	sort.Strings(all)
	matched := []string{}
	needle := strings.ToLower(strings.TrimSpace(query))
	for start := 0; start < len(all); start += 500 {
		end := start + 500
		if end > len(all) {
			end = len(all)
		}
		for id, info := range r.ResolveDetails(ctx, all[start:end]) {
			if info.Name != "" && strings.Contains(strings.ToLower(info.Name), needle) {
				matched = append(matched, id)
			}
		}
	}
	sort.Strings(matched)
	return matched, ctx.Err()
}
