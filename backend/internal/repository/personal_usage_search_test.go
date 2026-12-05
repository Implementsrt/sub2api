package repository

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/stretchr/testify/require"
)

func TestSessionSearchSQLScopesOwnerAndBindsInput(t *testing.T) {
	ctx := personalusage.WithSessionSearch(context.Background(), personalusage.SessionSearch{Owner: 7, Query: "' OR true --", IDs: []string{"child"}})
	conditions, args := appendSessionSearch(ctx, []string{"created_at>$1"}, []any{1}, "ul")
	require.Len(t, args, 4)
	require.Contains(t, conditions[1], "ul.user_id=$2")
	require.Contains(t, conditions[1], "ANY($4::text[])")
	require.NotContains(t, conditions[1], "' OR true --")
	plain, plainArgs := appendSessionSearchQuery(context.Background(), "SELECT id FROM usage_logs WHERE true", nil, "")
	require.Equal(t, "SELECT id FROM usage_logs WHERE true", plain)
	require.Empty(t, plainArgs)
}

func TestSessionSearchPaginationAndStatsIntegration(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	schema := "test_session_search"
	_, err = db.ExecContext(ctx, `CREATE SCHEMA `+schema)
	require.NoError(t, err)
	defer db.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	isolated, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer isolated.Close()
	_, err = isolated.Exec(`CREATE TABLE usage_logs(id bigint,user_id bigint,session_id text,actual_cost numeric);
 CREATE TABLE fork_usage_execution_identity(usage_id bigint,user_id bigint,thread_id text,subagent text,request_kind text);
 INSERT INTO usage_logs VALUES(1,7,'parent',1),(2,7,'parent',2),(3,8,'parent',4),(4,7,'parent',8);
 INSERT INTO fork_usage_execution_identity VALUES(1,7,'child','','turn'),(4,7,'','guardian','turn');`)
	require.NoError(t, err)
	for _, test := range []struct {
		search personalusage.SessionSearch
		want   int
	}{
		{personalusage.SessionSearch{Owner: 7, Query: "title", IDs: []string{"parent"}}, 1},
		{personalusage.SessionSearch{Owner: 7, Query: "title", IDs: []string{"child"}}, 1},
		{personalusage.SessionSearch{Owner: 7, Query: "parent"}, 3},
		{personalusage.SessionSearch{Owner: 8, Query: "title", IDs: []string{"parent"}}, 1},
		{personalusage.SessionSearch{Owner: 7, Query: "missing"}, 0},
	} {
		searchCtx := personalusage.WithSessionSearch(ctx, test.search)
		query, args := appendSessionSearchQuery(searchCtx, "SELECT count(*) FROM usage_logs WHERE true", nil, "")
		var count int
		require.NoError(t, isolated.QueryRow(query, args...).Scan(&count))
		require.Equal(t, test.want, count)
		query, args = appendSessionSearchQuery(searchCtx, "SELECT COALESCE(sum(ul.actual_cost),0) FROM usage_logs ul WHERE true", nil, "ul")
		var total float64
		require.NoError(t, isolated.QueryRow(query, args...).Scan(&total))
		if test.want == 0 {
			require.Zero(t, total)
		} else {
			require.Positive(t, total)
		}
	}
}
