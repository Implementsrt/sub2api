package middleware

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func PersonalUsageSearch() gin.HandlerFunc {
	resolver := personalusage.NewTitleResolver()
	return func(c *gin.Context) {
		query := strings.TrimSpace(c.Query("session_search"))
		if query == "" || c.Request.Method != "GET" {
			c.Next()
			return
		}
		if len([]rune(query)) > 512 {
			response.BadRequest(c, "会话搜索最多 512 个字符")
			c.Abort()
			return
		}
		subject, ok := GetAuthSubjectFromContext(c)
		if !ok || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Forbidden(c, "会话搜索仅供已登录用户查询自己的记录")
			c.Abort()
			return
		}
		search := personalusage.SessionSearch{Owner: subject.UserID, Query: query}
		if os.Getenv("PERSONAL_USAGE_LOCAL_TITLES") != "false" {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
			ids, err := resolver.Search(ctx, query)
			cancel()
			if err != nil {
				response.Error(c, 503, "本机会话标题读取超时，请重试")
				c.Abort()
				return
			}
			search.IDs = ids
		}
		c.Request = c.Request.WithContext(personalusage.WithSessionSearch(c.Request.Context(), search))
		c.Next()
	}
}
