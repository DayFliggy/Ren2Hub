package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/setting"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v81"
)

func TestStripeFractionalCheckout(t *testing.T) {
	previous := stripe.GetBackend(stripe.APIBackend)
	oldKey, oldPrice := setting.StripeApiSecret, setting.StripePriceId
	t.Cleanup(func() {
		stripe.SetBackend(stripe.APIBackend, previous)
		setting.StripeApiSecret, setting.StripePriceId = oldKey, oldPrice
	})
	setting.StripeApiSecret, setting.StripePriceId = "sk_"+t.Name(), "price_test"
	var prices, sessions, expired atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/prices/price_test":
			amount := 200
			if prices.Add(1) == 3 {
				amount = 201
			}
			fmt.Fprintf(w, `{"id":"price_test","active":true,"currency":"usd","billing_scheme":"per_unit","type":"one_time","unit_amount":%d,"product":"prod_test","tax_behavior":"exclusive"}`, amount)
		case "POST /v1/checkout/sessions":
			assert.Equal(t, "1", r.FormValue("line_items[0][quantity]"))
			assert.Equal(t, "300", r.FormValue("line_items[0][price_data][unit_amount]"))
			assert.Equal(t, "prod_test", r.FormValue("line_items[0][price_data][product]"))
			assert.Equal(t, "exclusive", r.FormValue("line_items[0][price_data][tax_behavior]"))
			subtotal := 300
			if sessions.Add(1) == 2 {
				subtotal++
			}
			fmt.Fprintf(w, `{"id":"cs_test","url":"https://example.invalid/checkout","currency":"usd","status":"open","amount_subtotal":%d}`, subtotal)
		case "POST /v1/checkout/sessions/cs_test/expire":
			expired.Add(1)
			fmt.Fprint(w, `{"id":"cs_test","status":"expired"}`)
		default:
			t.Errorf("unexpected Stripe request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	stripe.SetBackend(stripe.APIBackend, stripe.GetBackendWithConfig(stripe.APIBackend, &stripe.BackendConfig{URL: stripe.String(server.URL), HTTPClient: server.Client(), MaxNetworkRetries: stripe.Int64(0)}))
	q := stripeTopUpQuote{units: decimal.New(15, -1), unitPrice: decimal.NewFromInt(2), total: decimal.NewFromInt(3), quota: 750000}
	checkout := func() (*stripe.CheckoutSession, error) {
		return createStripeTopUpSession(t.Context(), "", "", q, "https://example.invalid/done", "https://example.invalid/cancel")
	}
	session, err := checkout()
	require.NoError(t, err)
	require.Equal(t, int64(300), session.AmountSubtotal)
	require.Zero(t, expired.Load())
	session, err = checkout()
	require.ErrorContains(t, err, "subtotal")
	require.Nil(t, session)
	require.Equal(t, int32(1), expired.Load())
	session, err = checkout()
	require.ErrorContains(t, err, "unit price")
	require.Nil(t, session)
	require.Equal(t, int32(2), sessions.Load())
}
