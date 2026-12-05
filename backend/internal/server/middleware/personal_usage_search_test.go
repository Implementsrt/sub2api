package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPersonalUsageSearchOwnerAndValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("PERSONAL_USAGE_LOCAL_TITLES", "false")
	for _, test := range []struct {
		query            string
		auth, restricted bool
		status           int
	}{
		{"title", true, false, 200}, {"title", false, false, 403}, {"title", true, true, 403}, {strings.Repeat("x", 513), true, false, 400},
	} {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			if test.auth {
				c.Set(string(ContextKeyUser), AuthSubject{UserID: 7})
			}
			if test.restricted {
				c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{KeyID: "limited"}))
			}
		})
		router.Use(PersonalUsageSearch())
		router.GET("/usage", func(c *gin.Context) {
			search, ok := personalusage.SessionSearchFrom(c.Request.Context())
			require.True(t, ok)
			require.EqualValues(t, 7, search.Owner)
			require.Equal(t, "title", search.Query)
			require.Empty(t, search.IDs)
			c.Status(200)
		})
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/usage?session_search="+test.query, nil)
		router.ServeHTTP(recorder, request)
		require.Equal(t, test.status, recorder.Code)
	}
}
