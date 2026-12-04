package personalusage

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const desktopTestID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
const desktopCLIID = "bbbbbbbb-bbbb-cccc-dddd-eeeeeeeeeeee"
const desktopPreviousID = "cccccccc-bbbb-cccc-dddd-eeeeeeeeeeee"

func writeTitleFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityTitlesReadOnlyAndRename(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "conversation_summaries.db")
	r := &TitleResolver{AntigravityHome: home}
	if got := r.Resolve(context.Background(), []string{desktopTestID}); got[desktopTestID] != "" {
		t.Fatal("missing database must not supply a title")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("resolver must not create a missing database")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE conversation_summaries(conversation_id TEXT PRIMARY KEY, title TEXT, preview TEXT);
		INSERT INTO conversation_summaries VALUES('` + desktopTestID + `', 'Antigravity 名称', 'private message');`); err != nil {
		t.Fatal(err)
	}
	if got := r.Resolve(context.Background(), []string{desktopTestID, "../secret", "local_../../secret"}); len(got) != 1 || got[desktopTestID] != "Antigravity 名称" {
		t.Fatalf("unexpected exact title lookup: %#v", got)
	}
	if _, err = db.Exec("UPDATE conversation_summaries SET title = ?", "已重命名\n会话"); err != nil {
		t.Fatal(err)
	}
	if got := r.Resolve(context.Background(), []string{desktopTestID}); got[desktopTestID] != "已重命名 会话" {
		t.Fatalf("rename not reflected: %#v", got)
	}
	readOnly, err := openTitleDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	if _, err := readOnly.Exec("UPDATE conversation_summaries SET title = 'modified'"); err == nil {
		t.Fatal("title connection must reject writes")
	}
}

func TestClaudeAutomaticTitleAndManualPriority(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "projects", "fixture", desktopTestID+".jsonl")
	r := &TitleResolver{ClaudeHome: home}
	write := func(lines ...map[string]string) {
		t.Helper()
		data := ""
		for _, row := range lines {
			b, _ := json.Marshal(row)
			data += string(b) + "\n"
		}
		writeTitleFixture(t, path, data)
	}
	auto := map[string]string{"type": "ai-title", "sessionId": desktopTestID, "aiTitle": "自动名称"}
	manual := map[string]string{"type": "custom-title", "sessionId": desktopTestID, "customTitle": "手动名称"}
	write(auto, map[string]string{"type": "ai-title", "sessionId": desktopCLIID, "aiTitle": "wrong session"})
	if r.Resolve(context.Background(), []string{desktopTestID})[desktopTestID] != "自动名称" {
		t.Fatal("automatic title must match its own session")
	}
	write(manual, auto)
	if r.Resolve(context.Background(), []string{desktopTestID})[desktopTestID] != "手动名称" {
		t.Fatal("manual title must override a later automatic title")
	}
	write(manual, auto, map[string]string{"type": "custom-title", "sessionId": desktopTestID, "customTitle": ""})
	if r.Resolve(context.Background(), []string{desktopTestID})[desktopTestID] != "自动名称" {
		t.Fatal("clearing manual metadata must restore the automatic title")
	}
	write(map[string]string{"type": "user", "sessionId": desktopTestID, "message": "never display this prompt"})
	if r.Resolve(context.Background(), []string{desktopTestID})[desktopTestID] != "" {
		t.Fatal("message content is not a title")
	}
}

func TestClaudeDesktopCodeIndexAndPreviousCLI(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "claude-code-sessions", "account", "org", "local_"+desktopTestID+".json")
	write := func(title string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{
			"sessionId": "local_" + desktopTestID, "cliSessionId": desktopCLIID,
			"previousCliSessionIds": []string{desktopPreviousID}, "title": title,
			"lastActivityAt": 1000, "cwd": "private working directory", "initialPrompt": "private prompt",
		})
		writeTitleFixture(t, path, string(b))
	}
	write("Desktop 名称")
	r := &TitleResolver{ClaudeDesktopHomes: []string{home}}
	ids := []string{desktopTestID, "local_" + desktopTestID, desktopCLIID, desktopPreviousID}
	for _, id := range ids {
		if r.Resolve(context.Background(), ids)[id] != "Desktop 名称" {
			t.Fatalf("missing desktop/CLI mapping for %s", id)
		}
	}
	write("重命名后的桌面会话")
	if r.Resolve(context.Background(), ids)[desktopPreviousID] != "重命名后的桌面会话" {
		t.Fatal("old CLI usage must reflect the current desktop title")
	}
	writeTitleFixture(t, path, `{"sessionId":"local_`+desktopCLIID+`","cliSessionId":"`+desktopCLIID+`","title":"mismatched file"}`)
	if r.Resolve(context.Background(), ids)[desktopCLIID] != "" {
		t.Fatal("mismatched index identity must not supply a title")
	}
	writeTitleFixture(t, path, `{"sessionId":"local_`+desktopTestID+`","title":"truncated"`)
	if r.Resolve(context.Background(), ids)[desktopTestID] != "" {
		t.Fatal("partial writes must be ignored")
	}
}

func TestDesktopTitleConfigurationAndCancellation(t *testing.T) {
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(t.TempDir(), "agy"))
	t.Setenv("CLAUDE_DESKTOP_HOME", filepath.Join(t.TempDir(), "desktop"))
	r := NewTitleResolver()
	if r.AntigravityHome != os.Getenv("ANTIGRAVITY_HOME") || len(r.ClaudeDesktopHomes) != 1 || r.ClaudeDesktopHomes[0] != os.Getenv("CLAUDE_DESKTOP_HOME") {
		t.Fatal("configured desktop homes must take precedence")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := r.Resolve(ctx, []string{desktopTestID}); len(got) != 0 {
		t.Fatal("canceled lookup must not return titles")
	}
}
