package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetBuiltInToolPricesReturnsIndependentCopy(t *testing.T) {
	prices := GetBuiltInToolPrices()
	require.Equal(t, 10.0, prices["web_search"])
	require.Equal(t, 25.0, prices["web_search_preview:gpt-4o*"])
	prices["web_search"] = 0
	prices["custom_fn"] = 3

	again := GetBuiltInToolPrices()
	assert.Equal(t, 10.0, again["web_search"])
	assert.NotContains(t, again, "custom_fn")
}
