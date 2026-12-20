package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

// GetToolPricingDefaults exposes the compile-time tool price seed for the
// administrator editor. Operator configuration remains an override map and
// is intentionally not merged into this response.
func GetToolPricingDefaults(c *gin.Context) {
	common.ApiSuccess(c, operation_setting.GetBuiltInToolPrices())
}
