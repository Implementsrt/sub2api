package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRelayDeleteRejectsMissingOrInvalidRevision(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewUpstreamPricingHandler(&service.UpstreamPricingService{Manager: &upstreampricing.Manager{}})
	for _, body := range []string{"", "{}", `{"revision":0}`, `{"revision":-1}`, `{"revision":"invalid"}`} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "relayId", Value: "1"}}
		c.Request = httptest.NewRequest(http.MethodDelete, "/admin/relay-accounts/1", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		h.DeleteRelay(c)
		require.Equal(t, http.StatusBadRequest, w.Code, body)
	}
}
