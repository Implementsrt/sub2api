package repository

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/lib/pq"
)

func appendSessionSearch(ctx context.Context, conditions []string, args []any, alias string) ([]string, []any) {
	search, ok := personalusage.SessionSearchFrom(ctx)
	if !ok {
		return conditions, args
	}
	if alias == "" {
		alias = "usage_logs"
	}
	pos := len(args) + 1
	// Name matches use the exact title identity. Exact ID input also accepts
	// the original correlation ID; neither branch may escape the current owner.
	conditions = append(conditions, fmt.Sprintf(`(%[1]s.user_id=$%[2]d AND (
	 %[1]s.session_id=$%[3]d OR EXISTS(SELECT 1 FROM fork_usage_execution_identity si
	 WHERE si.usage_id=%[1]s.id AND si.user_id=$%[2]d AND si.thread_id=$%[3]d)
	 OR COALESCE(NULLIF((SELECT CASE WHEN ti.source='claude_code_v1' THEN split_part(ti.thread_id, ':', 1)
	 ELSE ti.thread_id END FROM fork_usage_execution_identity ti
	 WHERE ti.usage_id=%[1]s.id AND ti.user_id=$%[2]d),''),
	 CASE WHEN EXISTS(SELECT 1 FROM fork_usage_execution_identity ai WHERE ai.usage_id=%[1]s.id
	 AND ai.subagent<>'' AND ai.request_kind<>'tool') THEN '' ELSE %[1]s.session_id END)=ANY($%[4]d::text[])))`, alias, pos, pos+1, pos+2))
	args = append(args, search.Owner, search.Query, pq.Array(search.IDs))
	return conditions, args
}

func appendSessionSearchQuery(ctx context.Context, query string, args []any, alias string) (string, []any) {
	conditions, args := appendSessionSearch(ctx, nil, args, alias)
	if len(conditions) > 0 {
		query += " AND " + conditions[0]
	}
	return query, args
}
