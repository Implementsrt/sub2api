package personalusage

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func validTitleID(id string) bool {
	return uuidSession.MatchString(id) || (strings.HasPrefix(id, "local_") && uuidSession.MatchString(strings.TrimPrefix(id, "local_")))
}

// Existing files only: mode=ro must never create a client database or schema.
func openTitleDatabase(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	if !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	u.RawQuery = "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(100)"
	return sql.Open("sqlite", u.String())
}

func (r *TitleResolver) readAntigravityTitles(ctx context.Context, ids map[string]bool, titles map[string]string) {
	if r.AntigravityHome == "" || ctx.Err() != nil {
		return
	}
	db, err := openTitleDatabase(filepath.Join(r.AntigravityHome, "conversation_summaries.db"))
	if err != nil {
		return
	}
	defer db.Close()
	args, placeholders := []any{}, []string{}
	for id := range ids {
		if titles[id] == "" {
			args = append(args, id)
			placeholders = append(placeholders, "?")
		}
	}
	if len(args) == 0 {
		return
	}
	// Do not read preview, raw_summary or the full-text message tables.
	rows, err := db.QueryContext(ctx, "SELECT conversation_id, title FROM conversation_summaries WHERE conversation_id IN ("+strings.Join(placeholders, ",")+")", args...)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var title sql.NullString
		if rows.Scan(&id, &title) == nil && ids[id] {
			titles[id] = cleanTitle(title.String)
		}
	}
}

func claudeDesktopHomes(home string) []string {
	if configured := os.Getenv("CLAUDE_DESKTOP_HOME"); configured != "" {
		return []string{configured}
	}
	if configured := os.Getenv("CLAUDE_DESKTOP_HOMES"); configured != "" {
		return filepath.SplitList(configured)
	}
	switch runtime.GOOS {
	case "windows":
		homes := []string{}
		if roaming := os.Getenv("APPDATA"); roaming != "" {
			homes = append(homes, filepath.Join(roaming, "Claude"))
		}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			storeHomes, _ := filepath.Glob(filepath.Join(local, "Packages", "Claude_*", "LocalCache", "Roaming", "Claude"))
			homes = append(homes, storeHomes...)
		}
		return homes
	case "darwin":
		return []string{filepath.Join(home, "Library", "Application Support", "Claude")}
	default:
		config := os.Getenv("XDG_CONFIG_HOME")
		if config == "" {
			config = filepath.Join(home, ".config")
		}
		return []string{filepath.Join(config, "Claude")}
	}
}

// Desktop's persisted Code index maps its local session to the current and
// previous CLI sessions. Read title metadata only, never a generated prompt.
func (r *TitleResolver) readClaudeDesktopTitles(ctx context.Context, ids map[string]bool, titles map[string]string) {
	type candidate struct {
		title     string
		updatedAt int64
		ambiguous bool
	}
	found := map[string]candidate{}
	remaining := 8192
	for _, home := range r.ClaudeDesktopHomes {
		if home == "" {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(home, "claude-code-sessions", "*", "*", "local_*.json"))
		for _, path := range paths {
			if ctx.Err() != nil || remaining == 0 {
				return
			}
			remaining--
			var row struct {
				SessionID          string   `json:"sessionId"`
				CLISessionID       string   `json:"cliSessionId"`
				PreviousSessionIDs []string `json:"previousCliSessionIds"`
				Title              string   `json:"title"`
				LastActivityAt     int64    `json:"lastActivityAt"`
			}
			file, err := os.Open(path)
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
			file.Close()
			if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &row) != nil {
				continue
			}
			title := cleanTitle(row.Title)
			if title == "" || !strings.HasPrefix(row.SessionID, "local_") || !validTitleID(row.SessionID) || filepath.Base(path) != row.SessionID+".json" {
				continue
			}
			aliases := append([]string{row.SessionID, strings.TrimPrefix(row.SessionID, "local_"), row.CLISessionID}, row.PreviousSessionIDs...)
			for _, id := range aliases {
				if !ids[id] || !validTitleID(id) || titles[id] != "" {
					continue
				}
				old, exists := found[id]
				if !exists || row.LastActivityAt > old.updatedAt {
					found[id] = candidate{title: title, updatedAt: row.LastActivityAt}
				} else if row.LastActivityAt == old.updatedAt && title != old.title {
					old.ambiguous = true
					found[id] = old
				}
			}
		}
	}
	for id, value := range found {
		if !value.ambiguous {
			titles[id] = value.title
		}
	}
}
