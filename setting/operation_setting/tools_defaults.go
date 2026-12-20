package operation_setting

// GetBuiltInToolPrices returns the complete compile-time tool price seed.
// The returned map is independent from the billing index and can be safely
// serialized for read-only administrator displays.
func GetBuiltInToolPrices() map[string]float64 {
	prices := make(map[string]float64)
	seedHardcodedToolPrices(prices)
	return prices
}
