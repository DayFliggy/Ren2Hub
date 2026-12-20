package router

import (
	"net/http"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerToolPricingRoutes keeps the tool-pricing defaults endpoint in the
// local extension router. The built-in seed is read-only and must stay behind
// the same root dashboard session boundary as the pricing editor.
func registerToolPricingRoutes(api *gin.RouterGroup) {
	option := api.Group("/option/tool_pricing", middleware.RootAuth(), middleware.DisableCache())
	handleSessionRoute(option, http.MethodGet, "/defaults", controller.GetToolPricingDefaults)
}
