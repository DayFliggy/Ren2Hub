package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/checkout/session"
	"github.com/stripe/stripe-go/v81/price"
	"github.com/stripe/stripe-go/v81/webhook"
)

var stripeAdaptor = &StripeAdaptor{}

// StripePayRequest represents a payment request for Stripe checkout.
type StripePayRequest struct {
	// Amount uses the selected display unit, including raw tokens.
	Amount int64 `json:"amount"`
	// PaymentMethod specifies the payment method (e.g., "stripe").
	PaymentMethod string `json:"payment_method"`
	// SuccessURL is the optional custom URL to redirect after successful payment.
	// If empty, defaults to the server's console log page.
	SuccessURL string `json:"success_url,omitempty"`
	// CancelURL is the optional custom URL to redirect when payment is canceled.
	// If empty, defaults to the server's console topup page.
	CancelURL string `json:"cancel_url,omitempty"`
	service.TopUpBonusExpectation
}

type StripeAdaptor struct {
}

type stripeTopUpQuote struct {
	amount                  int64
	units, unitPrice, total decimal.Decimal
	quota                   int
}

func quoteStripeTopUp(amount int64) (stripeTopUpQuote, error) {
	if minimum := minimumTopUp(setting.StripeMinTopUp); amount < minimum {
		return stripeTopUpQuote{}, common.NewMessage("Top-up amount cannot be less than {{min}}", map[string]any{"min": minimum})
	}
	quota, err := validateTopUpQuota(amount)
	if err != nil {
		return stripeTopUpQuote{}, err
	}
	units := topUpUnits(amount)
	if units.GreaterThan(decimal.NewFromInt(10000)) {
		maximum := int64(10000)
		if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
			maximum = decimal.NewFromInt(maximum).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Floor().IntPart()
		}
		return stripeTopUpQuote{}, common.NewMessage("Top-up amount cannot exceed {{max}}", map[string]any{"max": maximum})
	}
	if !(setting.StripeUnitPrice > 0) || math.IsInf(setting.StripeUnitPrice, 0) {
		return stripeTopUpQuote{}, common.NewMessage("Invalid top-up amount")
	}
	unit := decimal.NewFromFloat(setting.StripeUnitPrice)
	total := units.Mul(unit).Round(2)
	if total.LessThanOrEqual(decimal.New(1, -2)) {
		return stripeTopUpQuote{}, common.NewMessage("Payment amount is too low")
	}
	return stripeTopUpQuote{amount: wholeTopUpUnits(units), units: units, unitPrice: unit, total: total, quota: quota}, nil
}

func checkedStripeQuote(c *gin.Context, amount int64) (stripeTopUpQuote, bool) {
	if !isStripeTopUpEnabled() {
		paymentError(c, common.NewMessage("Unsupported payment channel"))
		return stripeTopUpQuote{}, false
	}
	q, err := quoteStripeTopUp(amount)
	if err == nil {
		err = model.ValidateTopUpQuotaCapacity(c.GetInt("id"), q.quota)
	}
	if err != nil {
		paymentError(c, err)
		return stripeTopUpQuote{}, false
	}
	return q, true
}

func (*StripeAdaptor) RequestAmount(c *gin.Context, req *StripePayRequest) {
	q, ok := checkedStripeQuote(c, req.Amount)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": q.total.StringFixed(2)})
}

func (*StripeAdaptor) RequestPay(c *gin.Context, req *StripePayRequest) {
	if req.PaymentMethod != model.PaymentMethodStripe {
		paymentError(c, common.NewMessage("Unsupported payment channel"))
		return
	}
	quote, ok := checkedStripeQuote(c, req.Amount)
	if !ok {
		return
	}
	if req.SuccessURL != "" && common.ValidateRedirectURL(req.SuccessURL) != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Payment success redirect URL is not in the trusted domain list"), gin.H{"data": ""})
		return
	}

	if req.CancelURL != "" && common.ValidateRedirectURL(req.CancelURL) != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Payment cancel redirect URL is not in the trusted domain list"), gin.H{"data": ""})
		return
	}

	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil || user == nil {
		paymentError(c, common.NewMessage("User does not exist"))
		return
	}
	// Decided and confirmed before the Checkout Session exists; the order
	// below freezes this same result.
	bonus := quoteCreditedTopUpBonus(c, decimal.NewFromInt(int64(quote.quota)))
	if bonus == nil || !confirmTopUpBonus(c, req.TopUpBonusExpectation, bonus) {
		return
	}

	checkout, err := createStripeTopUpSession(c.Request.Context(), user.StripeCustomer, user.Email, quote, req.SuccessURL, req.CancelURL)
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Stripe failed to create Checkout Session user_id=%d amount=%d error=%q", id, req.Amount, err.Error()))
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}

	referenceId := stripeTradeNo(checkout.ID)
	topUp := &model.TopUp{
		Currency: strings.ToUpper(string(checkout.Currency)), PayAmount: stripePaymentAmount(checkout.AmountSubtotal, string(checkout.Currency)),
		UserId:          id,
		Amount:          quote.amount,
		Money:           quote.units.InexactFloat64(),
		TradeNo:         referenceId,
		PaymentMethod:   model.PaymentMethodStripe,
		PaymentProvider: model.PaymentProviderStripe,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	attachTopUpBonus(topUp, bonus)
	err = topUp.Insert()
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Stripe failed to create top-up order user_id=%d trade_no=%s amount=%d error=%q", id, referenceId, req.Amount, err.Error()))
		paymentError(c, common.NewMessage("Failed to create order"))
		return
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Stripe top-up order created user_id=%d trade_no=%s amount=%d money=%.2f", id, referenceId, req.Amount, quote.units.InexactFloat64()))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"pay_link": checkout.URL,
		},
	})
}

func RequestStripeAmount(c *gin.Context) {
	var req StripePayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	stripeAdaptor.RequestAmount(c, &req)
}

func RequestStripePay(c *gin.Context) {
	var req StripePayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	stripeAdaptor.RequestPay(c, &req)
}

func StripeWebhook(c *gin.Context) {
	ctx := c.Request.Context()
	if !isStripeWebhookEnabled() {
		logger.LogWarn(ctx, common.LogText("Stripe webhook rejected reason=webhook_disabled path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		c.AbortWithStatus(http.StatusForbidden)
		return
	}

	payload, err := io.ReadAll(c.Request.Body)
	if err != nil {
		logger.LogError(ctx, common.LogText("Stripe webhook failed to read request body path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}

	signature := c.GetHeader("Stripe-Signature")
	event, err := webhook.ConstructEventWithOptions(payload, signature, setting.StripeWebhookSecret, webhook.ConstructEventOptions{
		IgnoreAPIVersionMismatch: true,
	})

	if err != nil {
		logger.LogWarn(ctx, common.LogText("Stripe webhook signature verification failed path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}

	callerIp := c.ClientIP()
	logger.LogInfo(ctx, common.LogText("Stripe webhook signature verified event_type=%s client_ip=%s path=%q", string(event.Type), callerIp, c.Request.RequestURI))
	// A Stripe signature does not make a payer-supplied client_reference_id authoritative.
	if event.Data == nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	sessionID, _ := event.Data.Object["id"].(string)
	tradeNo := stripeTradeNo(sessionID)
	if event.GetObjectValue("mode") == "subscription" {
		rejectPaymentReceipt(ctx, model.PaymentProviderStripe, tradeNo, callerIp, "unsupported_checkout_mode")
		c.Status(http.StatusOK)
		return
	}
	var paymentErr error
	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted:
		paymentErr = sessionCompleted(ctx, event, tradeNo, callerIp)
	case stripe.EventTypeCheckoutSessionExpired:
		sessionExpired(ctx, event, tradeNo)
	case stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded:
		paymentErr = sessionAsyncPaymentSucceeded(ctx, event, tradeNo, callerIp)
	case stripe.EventTypeCheckoutSessionAsyncPaymentFailed:
		sessionAsyncPaymentFailed(ctx, tradeNo, callerIp)
	default:
		logger.LogInfo(ctx, common.LogText("Stripe webhook ignored event event_type=%s client_ip=%s", string(event.Type), callerIp))
	}

	if paymentErr != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.Status(http.StatusOK)
}

func sessionCompleted(ctx context.Context, event stripe.Event, referenceId, callerIp string) error {
	customerId := event.GetObjectValue("customer")
	status := event.GetObjectValue("status")
	if "complete" != status {
		logger.LogWarn(ctx, common.LogText("Stripe checkout.completed has unexpected status, ignored trade_no=%s status=%s client_ip=%s", referenceId, status, callerIp))
		return nil
	}

	paymentStatus := event.GetObjectValue("payment_status")
	if paymentStatus == "unpaid" {
		logger.LogInfo(ctx, common.LogText("Stripe Checkout payment not completed, waiting for async result trade_no=%s payment_status=%s client_ip=%s", referenceId, paymentStatus, callerIp))
		return nil
	}
	if paymentStatus != "paid" {
		rejectPaymentReceipt(ctx, model.PaymentProviderStripe, referenceId, callerIp, "payment_not_paid")
		return nil
	}

	return fulfillOrder(ctx, event, referenceId, customerId, callerIp)
}

// sessionAsyncPaymentSucceeded handles delayed payment methods (bank transfer, SEPA, etc.)
// that confirm payment after the checkout session completes.
func sessionAsyncPaymentSucceeded(ctx context.Context, event stripe.Event, referenceId, callerIp string) error {
	if event.GetObjectValue("payment_status") != "paid" {
		rejectPaymentReceipt(ctx, model.PaymentProviderStripe, referenceId, callerIp, "payment_not_paid")
		return nil
	}

	customerId := event.GetObjectValue("customer")
	logger.LogInfo(ctx, common.LogText("Stripe async payment succeeded trade_no=%s client_ip=%s", referenceId, callerIp))

	return fulfillOrder(ctx, event, referenceId, customerId, callerIp)
}

// sessionAsyncPaymentFailed marks orders as failed when delayed payment methods
// ultimately fail (e.g. bank transfer not received, SEPA rejected).
func sessionAsyncPaymentFailed(ctx context.Context, referenceId, callerIp string) {
	logger.LogWarn(ctx, common.LogText("Stripe async payment failed trade_no=%s client_ip=%s", referenceId, callerIp))

	if len(referenceId) == 0 {
		logger.LogWarn(ctx, common.LogText("Stripe async payment failed event missing order number client_ip=%s", callerIp))
		return
	}

	LockOrder(referenceId)
	defer UnlockOrder(referenceId)

	topUp := model.GetTopUpByTradeNo(referenceId)
	if topUp == nil {
		logger.LogWarn(ctx, common.LogText("Stripe async payment failed but local order not found trade_no=%s client_ip=%s", referenceId, callerIp))
		return
	}

	if topUp.PaymentProvider != model.PaymentProviderStripe {
		logger.LogWarn(ctx, common.LogText("Stripe async payment failed but order payment gateway mismatch trade_no=%s payment_provider=%s client_ip=%s", referenceId, topUp.PaymentProvider, callerIp))
		return
	}

	if topUp.Status != common.TopUpStatusPending {
		logger.LogInfo(ctx, common.LogText("Stripe async payment failed but order not pending, ignored trade_no=%s status=%s client_ip=%s", referenceId, topUp.Status, callerIp))
		return
	}

	topUp.Status = common.TopUpStatusFailed
	if err := topUp.Update(); err != nil {
		logger.LogError(ctx, common.LogText("Stripe failed to mark top-up order as failed trade_no=%s client_ip=%s error=%q", referenceId, callerIp, err.Error()))
		return
	}
	logger.LogInfo(ctx, common.LogText("Stripe top-up order marked as failed trade_no=%s client_ip=%s", referenceId, callerIp))
}

// fulfillOrder is the shared logic for crediting quota after payment is confirmed.
func fulfillOrder(ctx context.Context, event stripe.Event, referenceId string, customerId string, callerIp string) error {
	if len(referenceId) == 0 {
		rejectPaymentReceipt(ctx, model.PaymentProviderStripe, referenceId, callerIp, "missing_order")
		logger.LogWarn(ctx, common.LogText("Stripe order completion missing order number client_ip=%s", callerIp))
		return nil
	}

	LockOrder(referenceId)
	defer UnlockOrder(referenceId)
	receipt, err := stripeVerifiedReceipt(event)
	if err == nil {
		err = model.RechargeVerified(referenceId, customerId, callerIp, receipt)
	}
	if err != nil {
		if permanentPaymentReceiptError(err) {
			rejectPaymentReceipt(ctx, model.PaymentProviderStripe, referenceId, callerIp, "receipt_mismatch")
			return nil
		}
		logger.LogError(ctx, common.LogText("Stripe top-up processing failed trade_no=%s event_type=%s client_ip=%s error=%q", referenceId, string(event.Type), callerIp, err.Error()))
		return err
	}

	total, _ := strconv.ParseFloat(event.GetObjectValue("amount_total"), 64)
	currency := strings.ToUpper(event.GetObjectValue("currency"))
	logger.LogInfo(ctx, common.LogText("Stripe top-up succeeded trade_no=%s amount_total=%.2f currency=%s event_type=%s client_ip=%s", referenceId, total/100, currency, string(event.Type), callerIp))
	return nil
}

func sessionExpired(ctx context.Context, event stripe.Event, referenceId string) {
	status := event.GetObjectValue("status")
	if "expired" != status {
		logger.LogWarn(ctx, common.LogText("Stripe checkout.expired has unexpected status, ignored trade_no=%s status=%s", referenceId, status))
		return
	}

	if len(referenceId) == 0 {
		logger.LogWarn(ctx, common.LogText("Stripe checkout.expired missing order number"))
		return
	}

	LockOrder(referenceId)
	defer UnlockOrder(referenceId)
	err := model.UpdatePendingTopUpStatus(referenceId, model.PaymentProviderStripe, common.TopUpStatusExpired)
	if errors.Is(err, model.ErrTopUpNotFound) {
		logger.LogWarn(ctx, common.LogText("Stripe top-up order not found, cannot mark as expired trade_no=%s", referenceId))
		return
	}
	if err != nil {
		logger.LogError(ctx, common.LogText("Stripe top-up order expiry processing failed trade_no=%s error=%q", referenceId, err.Error()))
		return
	}

	logger.LogInfo(ctx, common.LogText("Stripe top-up order expired trade_no=%s", referenceId))
}

// The order key binds one local order to one server-created Checkout Session
// without exposing the session ID in wallet history.
func stripeTradeNo(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	return fmt.Sprintf("stripe_%x", common.Sha256Raw([]byte(sessionID))[:16])
}

func stripeMinorUnits(amount decimal.Decimal, currency stripe.Currency) decimal.Decimal {
	switch currency {
	case "bhd", "jod", "kwd", "omr", "tnd":
		// Stripe UAE supports these currencies in thousandths. The quote
		// is rounded to two decimals so the last digit is always zero.
		return amount.Shift(3)
	case "bif", "clp", "djf", "gnf", "jpy", "kmf", "krw", "mga", "pyg", "rwf", "vnd", "vuv", "xaf", "xof", "xpf":
		return amount
	default:
		return amount.Shift(2)
	}
}

func stripeMinorAmount(amount decimal.Decimal, currency stripe.Currency) (int64, error) {
	if currency == "" {
		return 0, errors.New("missing Stripe currency")
	}
	// ISK and UGX require two trailing zeroes even for whole-unit charges.
	if (currency == "isk" || currency == "ugx") && !amount.IsInteger() {
		return 0, errors.New("Stripe currency requires whole units")
	}
	amount = stripeMinorUnits(amount, currency)
	if !amount.IsPositive() || !amount.IsInteger() || amount.GreaterThan(decimal.NewFromInt(math.MaxInt64)) {
		return 0, errors.New("amount cannot be represented in Stripe currency")
	}
	return amount.IntPart(), nil
}

func stripeTopUpPrice(ctx context.Context, id string) (*stripe.Price, error) {
	key := setting.StripeApiSecret
	if id == "" || (!strings.HasPrefix(key, "sk_") && !strings.HasPrefix(key, "rk_")) {
		return nil, errors.New("invalid Stripe price configuration")
	}
	client := price.Client{B: stripe.GetBackend(stripe.APIBackend), Key: key}
	params := &stripe.PriceParams{}
	params.Context = ctx
	return client.Get(id, params)
}

func (q stripeTopUpQuote) usesConfiguredPrice() bool {
	return q.amount > 0 && q.unitPrice.Mul(decimal.NewFromInt(q.amount)).Equal(q.total)
}

func (q stripeTopUpQuote) lineItem(ctx context.Context) (*stripe.CheckoutSessionLineItemParams, error) {
	priceID := setting.StripePriceId
	// Ordinary whole-unit purchases keep using the configured Price directly.
	if q.usesConfiguredPrice() {
		return &stripe.CheckoutSessionLineItemParams{Price: stripe.String(priceID), Quantity: stripe.Int64(q.amount)}, nil
	}
	// Use the adjusted total without changing the number of units purchased.
	// Keep the configured product, currency and tax behavior for the inline price.
	p, err := stripeTopUpPrice(ctx, priceID)
	if err != nil {
		return nil, err
	}
	if !p.Active || p.Type != stripe.PriceTypeOneTime || p.BillingScheme != stripe.PriceBillingSchemePerUnit ||
		p.CustomUnitAmount != nil || p.TransformQuantity != nil || p.Product == nil || p.Product.ID == "" {
		return nil, errors.New("Stripe top-up requires an active one-time per-unit price")
	}
	unit := decimal.NewFromInt(p.UnitAmount)
	if p.UnitAmountDecimal > 0 && !math.IsInf(p.UnitAmountDecimal, 0) {
		unit = decimal.NewFromFloat(p.UnitAmountDecimal)
	}
	if !stripeMinorUnits(q.unitPrice, p.Currency).Equal(unit) {
		return nil, errors.New("Stripe price differs from the configured top-up unit price")
	}
	total, err := stripeMinorAmount(q.total, p.Currency)
	if err != nil {
		return nil, err
	}
	data := &stripe.CheckoutSessionLineItemPriceDataParams{
		Currency:   stripe.String(string(p.Currency)),
		Product:    stripe.String(p.Product.ID),
		UnitAmount: stripe.Int64(total),
	}
	if p.TaxBehavior == stripe.PriceTaxBehaviorExclusive || p.TaxBehavior == stripe.PriceTaxBehaviorInclusive {
		data.TaxBehavior = stripe.String(string(p.TaxBehavior))
	}
	return &stripe.CheckoutSessionLineItemParams{PriceData: data, Quantity: stripe.Int64(1)}, nil
}

func createStripeTopUpSession(ctx context.Context, customerId, email string, quote stripeTopUpQuote, successURL, cancelURL string) (*stripe.CheckoutSession, error) {
	if !strings.HasPrefix(setting.StripeApiSecret, "sk_") && !strings.HasPrefix(setting.StripeApiSecret, "rk_") {
		return nil, errors.New("invalid Stripe API key")
	}

	// Use custom URLs if provided, otherwise use defaults
	if successURL == "" {
		successURL = paymentReturnPath("/usage-logs")
	}
	if cancelURL == "" {
		cancelURL = paymentReturnPath("/wallet")
	}

	item, err := quote.lineItem(ctx)
	if err != nil {
		return nil, err
	}
	params := &stripe.CheckoutSessionParams{
		SuccessURL:          stripe.String(successURL),
		CancelURL:           stripe.String(cancelURL),
		LineItems:           []*stripe.CheckoutSessionLineItemParams{item},
		Mode:                stripe.String(string(stripe.CheckoutSessionModePayment)),
		AllowPromotionCodes: stripe.Bool(setting.StripePromotionCodesEnabled),
	}

	params.Context = ctx
	checkout, err := createStripeCheckoutSession(params, customerId, email)
	if err != nil {
		return nil, err
	}
	// Compare before customer-entered promotion codes and taxes.
	expected, err := stripeMinorAmount(quote.total, checkout.Currency)
	if err != nil || checkout.AmountSubtotal != expected {
		if checkout.Status == stripe.CheckoutSessionStatusOpen {
			client := session.Client{B: stripe.GetBackend(stripe.APIBackend), Key: setting.StripeApiSecret}
			expire := &stripe.CheckoutSessionExpireParams{}
			expire.Context = ctx
			if _, expireErr := client.Expire(checkout.ID, expire); expireErr != nil {
				return nil, fmt.Errorf("failed to expire Stripe Checkout with mismatched subtotal: %w", expireErr)
			}
		}
		return nil, errors.New("Stripe Checkout subtotal differs from the top-up quote")
	}
	return checkout, nil
}

func createStripeCheckoutSession(params *stripe.CheckoutSessionParams, customerId, email string) (*stripe.CheckoutSession, error) {
	if customerId == "" {
		if email != "" {
			params.CustomerEmail = stripe.String(email)
		}

		params.CustomerCreation = stripe.String(string(stripe.CheckoutSessionCustomerCreationAlways))
	} else {
		params.Customer = stripe.String(customerId)
	}

	client := session.Client{B: stripe.GetBackend(stripe.APIBackend), Key: setting.StripeApiSecret}
	checkout, err := client.New(params)
	if err != nil {
		return nil, err
	}
	if checkout.ID == "" || checkout.URL == "" {
		return nil, errors.New("Stripe returned an incomplete Checkout Session")
	}
	return checkout, nil
}

// Stripe reports checkout totals in its currency's minor units. UGX is a
// Stripe-specific two-decimal charge representation despite its ISO exponent.
func stripePaymentAmount(minor int64, currency string) string {
	currency = strings.ToUpper(currency)
	if currency == "" {
		return ""
	}
	exponent := int32(-2)
	switch currency {
	case "BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "VND", "VUV", "XAF", "XOF", "XPF":
		exponent = 0
	case "BHD", "JOD", "KWD", "OMR", "TND":
		exponent = -3
	}
	return decimal.New(minor, exponent).String()
}
