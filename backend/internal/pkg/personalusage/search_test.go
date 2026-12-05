package personalusage

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearchUsesCurrentTitlesAndDesktopAliases(t *testing.T) {
	home := t.TempDir()
	writeTitleFixture(t, filepath.Join(home, "session_index.jsonl"), `{"id":"`+desktopTestID+`","thread_name":"Old title"}`)
	db, err := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE threads(id TEXT PRIMARY KEY,title TEXT); INSERT INTO threads VALUES(?,?)`, desktopTestID, "最新会话 New Title")
	require.NoError(t, err)
	defer db.Close()
	r := &TitleResolver{CodexHome: home}
	ids, err := r.Search(context.Background(), "new TITLE")
	require.NoError(t, err)
	require.Equal(t, []string{desktopTestID}, ids)
	ids, err = r.Search(context.Background(), "Old title")
	require.NoError(t, err)
	require.Empty(t, ids)
	_, err = db.Exec(`UPDATE threads SET title='改名后的会话'`)
	require.NoError(t, err)
	ids, err = r.Search(context.Background(), "改名后")
	require.NoError(t, err)
	require.Equal(t, []string{desktopTestID}, ids)
	writeTitleFixture(t, filepath.Join(home, "claude-code-sessions", "account", "org", "local_"+desktopTestID+".json"),
		`{"sessionId":"local_`+desktopTestID+`","cliSessionId":"`+desktopCLIID+`","previousCliSessionIds":["`+desktopPreviousID+`"],"title":"Desktop Search","lastActivityAt":1}`)
	r = &TitleResolver{ClaudeDesktopHomes: []string{home}}
	ids, err = r.Search(context.Background(), "desktop search")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{desktopTestID, "local_" + desktopTestID, desktopCLIID, desktopPreviousID}, ids)
}
func TestSearchCacheScopesOwnerAndResolvedIDs(t *testing.T) {
	base := context.Background()
	require.Empty(t, SearchCacheKey(base))
	a := WithSessionSearch(base, SessionSearch{Owner: 1, Query: "work", IDs: []string{desktopTestID}})
	b := WithSessionSearch(base, SessionSearch{Owner: 2, Query: "work", IDs: []string{desktopTestID}})
	c := WithSessionSearch(base, SessionSearch{Owner: 1, Query: "work", IDs: []string{desktopCLIID}})
	require.NotEqual(t, SearchCacheKey(a), SearchCacheKey(b))
	require.NotEqual(t, SearchCacheKey(a), SearchCacheKey(c))
	ctx, cancel := context.WithCancel(base)
	cancel()
	_, err := (&TitleResolver{}).Search(ctx, "anything")
	require.Error(t, err)
}
