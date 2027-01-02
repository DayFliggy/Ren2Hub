package controller

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func confirmPaymentComplianceForTest(t *testing.T) {
	t.Helper()
	paymentSetting := operation_setting.GetPaymentSetting()
	originalConfirmed := paymentSetting.ComplianceConfirmed
	originalTermsVersion := paymentSetting.ComplianceTermsVersion
	t.Cleanup(func() {
		paymentSetting.ComplianceConfirmed = originalConfirmed
		paymentSetting.ComplianceTermsVersion = originalTermsVersion
	})
	paymentSetting.ComplianceConfirmed = true
	paymentSetting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
}

func TestStripeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPISecret := setting.StripeApiSecret
	originalWebhookSecret := setting.StripeWebhookSecret
	originalPriceID := setting.StripePriceId
	t.Cleanup(func() {
		setting.StripeApiSecret = originalAPISecret
		setting.StripeWebhookSecret = originalWebhookSecret
		setting.StripePriceId = originalPriceID
	})

	setting.StripeWebhookSecret = ""
	setting.StripeApiSecret = "sk_test_123"
	setting.StripePriceId = "price_123"
	require.False(t, isStripeWebhookEnabled())

	setting.StripeWebhookSecret = "whsec_test"
	require.True(t, isStripeWebhookEnabled())

	setting.StripePriceId = ""
	require.False(t, isStripeWebhookEnabled())
}

func TestCreemWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPIKey := setting.CreemApiKey
	originalProducts := setting.CreemProducts
	originalWebhookSecret := setting.CreemWebhookSecret
	t.Cleanup(func() {
		setting.CreemApiKey = originalAPIKey
		setting.CreemProducts = originalProducts
		setting.CreemWebhookSecret = originalWebhookSecret
	})

	setting.CreemWebhookSecret = ""
	setting.CreemApiKey = "creem_api_key"
	setting.CreemProducts = `[{"productId":"prod_123"}]`
	require.False(t, isCreemWebhookEnabled())

	setting.CreemWebhookSecret = "creem_secret"
	require.True(t, isCreemWebhookEnabled())

	setting.CreemProducts = "[]"
	require.False(t, isCreemWebhookEnabled())
}

func TestWaffoWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalEnabled := setting.WaffoEnabled
	originalSandbox := setting.WaffoSandbox
	originalAPIKey := setting.WaffoApiKey
	originalPrivateKey := setting.WaffoPrivateKey
	originalPublicCert := setting.WaffoPublicCert
	originalSandboxAPIKey := setting.WaffoSandboxApiKey
	originalSandboxPrivateKey := setting.WaffoSandboxPrivateKey
	originalSandboxPublicCert := setting.WaffoSandboxPublicCert
	t.Cleanup(func() {
		setting.WaffoEnabled = originalEnabled
		setting.WaffoSandbox = originalSandbox
		setting.WaffoApiKey = originalAPIKey
		setting.WaffoPrivateKey = originalPrivateKey
		setting.WaffoPublicCert = originalPublicCert
		setting.WaffoSandboxApiKey = originalSandboxAPIKey
		setting.WaffoSandboxPrivateKey = originalSandboxPrivateKey
		setting.WaffoSandboxPublicCert = originalSandboxPublicCert
	})

	setting.WaffoEnabled = true
	setting.WaffoSandbox = false
	setting.WaffoApiKey = ""
	setting.WaffoPrivateKey = "private"
	setting.WaffoPublicCert = "public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoApiKey = "api"
	require.True(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = false
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = true
	setting.WaffoSandbox = true
	setting.WaffoSandboxApiKey = ""
	setting.WaffoSandboxPrivateKey = "sandbox_private"
	setting.WaffoSandboxPublicCert = "sandbox_public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoSandboxApiKey = "sandbox_api"
	require.True(t, isWaffoWebhookEnabled())
}

func TestWaffoPancakeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalMerchantID := setting.WaffoPancakeMerchantID
	originalPrivateKey := setting.WaffoPancakePrivateKey
	originalProductID := setting.WaffoPancakeProductID
	t.Cleanup(func() {
		setting.WaffoPancakeMerchantID = originalMerchantID
		setting.WaffoPancakePrivateKey = originalPrivateKey
		setting.WaffoPancakeProductID = originalProductID
	})

	// Presence of all three credentials enables the gateway. Webhook public
	// keys are bundled in the SDK and there is no separate Enabled toggle —
	// clear any of the three fields to disable.
	setting.WaffoPancakeMerchantID = ""
	setting.WaffoPancakePrivateKey = "private"
	setting.WaffoPancakeProductID = "product"
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeMerchantID = "merchant"
	require.True(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = ""
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = "product"
	setting.WaffoPancakePrivateKey = ""
	require.False(t, isWaffoPancakeWebhookEnabled())
}

func TestEpayWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalPayAddress := operation_setting.PayAddress
	originalEpayID := operation_setting.EpayId
	originalEpayKey := operation_setting.EpayKey
	paymentSetting := operation_setting.GetPaymentSetting()
	originalSignType := paymentSetting.EpaySignType
	originalMerchantPrivateKey := paymentSetting.EpayMerchantPrivateKey
	originalPlatformPublicKey := paymentSetting.EpayPlatformPublicKey
	originalPayMethods := operation_setting.PayMethods
	t.Cleanup(func() {
		operation_setting.PayAddress = originalPayAddress
		operation_setting.EpayId = originalEpayID
		operation_setting.EpayKey = originalEpayKey
		paymentSetting.EpaySignType = originalSignType
		paymentSetting.EpayMerchantPrivateKey = originalMerchantPrivateKey
		paymentSetting.EpayPlatformPublicKey = originalPlatformPublicKey
		operation_setting.PayMethods = originalPayMethods
	})

	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.EpayKey = ""
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeMD5
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	require.False(t, isEpayWebhookEnabled())

	operation_setting.EpayKey = "epay_key"
	require.True(t, isEpayWebhookEnabled())

	operation_setting.PayMethods = nil
	require.False(t, isEpayWebhookEnabled())

	// RSA needs both keys, and the MD5 key no longer counts.
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeRSA
	paymentSetting.EpayMerchantPrivateKey = "merchant_private_key"
	paymentSetting.EpayPlatformPublicKey = ""
	require.False(t, isEpayWebhookEnabled())

	paymentSetting.EpayPlatformPublicKey = "platform_public_key"
	operation_setting.EpayKey = ""
	require.True(t, isEpayWebhookEnabled())
}

// epayCallbackCase is one callback sent to every Epay callback endpoint.
type epayCallbackCase struct {
	name         string
	params       map[string]string
	validPending bool
}

// setupEpayCallbackTest configures an Epay gateway and leaves model.DB nil:
// rejected callbacks and valid non-success events must never reach settlement,
// so an accidental attempt to settle fails the test.
func setupEpayCallbackTest(t *testing.T) {
	t.Helper()
	confirmPaymentComplianceForTest(t)
	originalPayAddress := operation_setting.PayAddress
	originalEpayID := operation_setting.EpayId
	originalEpayKey := operation_setting.EpayKey
	paymentSetting := operation_setting.GetPaymentSetting()
	originalSignType := paymentSetting.EpaySignType
	originalMerchantPrivateKey := paymentSetting.EpayMerchantPrivateKey
	originalPlatformPublicKey := paymentSetting.EpayPlatformPublicKey
	originalPayMethods := operation_setting.PayMethods
	originalServerAddress := system_setting.ServerAddress
	originalDB := model.DB
	t.Cleanup(func() {
		operation_setting.PayAddress = originalPayAddress
		operation_setting.EpayId = originalEpayID
		operation_setting.EpayKey = originalEpayKey
		paymentSetting.EpaySignType = originalSignType
		paymentSetting.EpayMerchantPrivateKey = originalMerchantPrivateKey
		paymentSetting.EpayPlatformPublicKey = originalPlatformPublicKey
		operation_setting.PayMethods = originalPayMethods
		system_setting.ServerAddress = originalServerAddress
		model.DB = originalDB
	})
	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	system_setting.ServerAddress = "https://dashboard.example.com"
	model.DB = nil
}

// assertEpayCallbacksVerifyBeforeSettlement sends each callback to the top-up
// and subscription endpoints by GET and POST. Only a valid pending callback is
// accepted; every other callback is rejected.
func assertEpayCallbacksVerifyBeforeSettlement(t *testing.T, cases []epayCallbackCase) {
	t.Helper()
	endpoints := []struct {
		name             string
		path             string
		handler          gin.HandlerFunc
		status           int
		rejectedBody     string
		pendingBody      string
		rejectedLocation string
		pendingLocation  string
	}{
		{
			name: "topup notify", path: "/api/user/epay/notify", handler: EpayNotify,
			status: http.StatusOK, rejectedBody: "fail", pendingBody: "success",
		},
	}
	router := gin.New()
	for _, endpoint := range endpoints {
		router.Any(endpoint.path, endpoint.handler)
	}
	for _, endpoint := range endpoints {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			for _, tc := range cases {
				t.Run(endpoint.name+"/"+method+"/"+tc.name, func(t *testing.T) {
					params := url.Values{}
					for key, value := range tc.params {
						params.Set(key, value)
					}
					request := httptest.NewRequest(method, endpoint.path+"?"+params.Encode(), nil)
					if method == http.MethodPost {
						request = httptest.NewRequest(method, endpoint.path, strings.NewReader(params.Encode()))
						request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					}
					recorder := httptest.NewRecorder()
					require.NotPanics(t, func() { router.ServeHTTP(recorder, request) })
					assert.Equal(t, endpoint.status, recorder.Code)
					wantBody, wantLocation := endpoint.rejectedBody, endpoint.rejectedLocation
					if tc.validPending {
						wantBody, wantLocation = endpoint.pendingBody, endpoint.pendingLocation
					}
					if wantBody != "" {
						assert.Equal(t, wantBody, recorder.Body.String())
					}
					assert.Equal(t, wantLocation, recorder.Header().Get("Location"))
				})
			}
		}
	}
}

// newEpayRSAKeyPairForTest returns a throwaway key pair as single-line Base64
// text, the format Epay merchant consoles show.
func newEpayRSAKeyPairForTest(t *testing.T) (string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(privateDER), base64.StdEncoding.EncodeToString(publicDER)
}

func TestEpayCallbacksVerifyBeforeSettlement(t *testing.T) {
	setupEpayCallbackTest(t)
	paymentSetting := operation_setting.GetPaymentSetting()
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeMD5
	operation_setting.EpayKey = "test-key"
	require.True(t, isEpayWebhookEnabled())

	// Both ambiguous maps below had this same valid signing string in v0.0.4.
	// This must fail because of parameter ambiguity, not a mismatched signature.
	ambiguousSign := epay.MD5String("money=1.00&name=item&out_trade_no=other&out_trade_no=order&pid=epay_id&trade_status=TRADE_SUCCESS&type=alipay", "test-key")
	pendingSign := epay.MD5String("money=1.00&name=item%26other&out_trade_no=order&pid=epay_id&trade_status=WAIT_BUYER_PAY&type=alipay", "test-key")
	rows := []struct {
		name         string
		productName  string
		tradeNo      string
		status       string
		sign         string
		validPending bool
	}{
		{"separator in product name", "item&out_trade_no=other", "order", epay.StatusTradeSuccess, ambiguousSign, false},
		{"separator in order number", "item", "other&out_trade_no=order", epay.StatusTradeSuccess, ambiguousSign, false},
		{"invalid signature", "item", "order", epay.StatusTradeSuccess, "invalid", false},
		{"missing signature", "item", "order", epay.StatusTradeSuccess, "", false},
		{"valid pending with literal percent escape", "item%26other", "order", "WAIT_BUYER_PAY", pendingSign, true},
	}
	cases := make([]epayCallbackCase, 0, len(rows))
	for _, row := range rows {
		params := map[string]string{
			"pid": "epay_id", "type": "alipay", "money": "1.00",
			"name": row.productName, "out_trade_no": row.tradeNo,
			"trade_status": row.status, "sign_type": "MD5",
		}
		if row.sign != "" {
			params["sign"] = row.sign
		}
		cases = append(cases, epayCallbackCase{name: row.name, params: params, validPending: row.validPending})
	}
	assertEpayCallbacksVerifyBeforeSettlement(t, cases)
}

// The matrix runner selects a real isolated database for both settings and
// callback settlement; signature-only rejection checks still run with DB nil.
func useEpayMatrixDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	dialect := os.Getenv("TEST_TASK_DB_DIALECT")
	if dialect == "" {
		dialect = "sqlite"
	}
	dsn := ""
	if dialect != "sqlite" {
		dsn = os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
		require.NotEmpty(t, dsn)
	}
	db := modelManagementDB(t, dialect, dsn)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.Log{}, &model.AffiliateRecord{}, &model.TopUpBonusDecisionRecord{}, &model.TopUpBonusConfigVersion{}, &model.TopUpBonusUsageHourly{}, &model.SystemTask{}))
	if dialect == "sqlite" {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		sqlDB.SetMaxOpenConns(1)
	}
	return db
}

func TestEpayRSAModeSignsOrdersAndVerifiesCallbacks(t *testing.T) {
	setupEpayCallbackTest(t)
	paymentSetting := operation_setting.GetPaymentSetting()
	merchantPrivateKey, merchantPublicKey := newEpayRSAKeyPairForTest(t)
	platformPrivateKey, platformPublicKey := newEpayRSAKeyPairForTest(t)
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeRSA
	// A leftover MD5 key must not be accepted once RSA is selected.
	operation_setting.EpayKey = "test-key"
	paymentSetting.EpayMerchantPrivateKey = merchantPrivateKey
	paymentSetting.EpayPlatformPublicKey = platformPublicKey
	require.True(t, isEpayWebhookEnabled())

	client := GetEpayClient()
	require.NotNil(t, client)
	notifyURL, err := url.Parse("https://dashboard.example.com/api/user/epay/notify")
	require.NoError(t, err)
	returnURL, err := url.Parse("https://dashboard.example.com/usage-logs")
	require.NoError(t, err)
	paymentURL, order, err := client.Purchase(&epay.PurchaseArgs{
		Type: "alipay", ServiceTradeNo: "order", Name: "TUC1", Money: "1.00",
		Device: epay.PC, NotifyUrl: notifyURL, ReturnUrl: returnURL,
	})
	require.NoError(t, err)
	assert.Equal(t, "https://pay.example.com/api/pay/submit", paymentURL)
	assert.Equal(t, epay.SignTypeRSA, order["sign_type"])

	// The platform side holds the merchant public key and signs callbacks with its own private key.
	platform, err := epay.NewClient(&epay.Config{
		PartnerID: "epay_id", SignType: epay.SignTypeRSA,
		MerchantPrivateKey: platformPrivateKey, PlatformPublicKey: merchantPublicKey,
	}, "https://pay.example.com")
	require.NoError(t, err)
	verifiedOrder, err := platform.Verify(order)
	require.NoError(t, err)
	assert.True(t, verifiedOrder.VerifyStatus)

	pending, err := platform.SignParams(map[string]string{
		"type": "alipay", "money": "1.00", "name": "item", "out_trade_no": "order", "trade_status": "WAIT_BUYER_PAY",
	})
	require.NoError(t, err)
	paidFields := map[string]string{
		"type": "alipay", "money": "1.00", "name": "item", "out_trade_no": "order", "trade_status": epay.StatusTradeSuccess,
	}
	paid, err := platform.SignParams(paidFields)
	require.NoError(t, err)
	tampered := maps.Clone(paid)
	tampered["money"] = "100.00"
	merchantSigned, err := client.SignParams(paidFields)
	require.NoError(t, err)
	md5Client, err := epay.NewClient(&epay.Config{PartnerID: "epay_id", Key: "test-key"}, "https://pay.example.com")
	require.NoError(t, err)
	md5Signed, err := md5Client.SignParams(paidFields)
	require.NoError(t, err)
	otherMerchantPlatform, err := epay.NewClient(&epay.Config{
		PartnerID: "other_merchant", SignType: epay.SignTypeRSA,
		MerchantPrivateKey: platformPrivateKey, PlatformPublicKey: merchantPublicKey,
	}, "https://pay.example.com")
	require.NoError(t, err)
	otherMerchantPaid, err := otherMerchantPlatform.SignParams(paidFields)
	require.NoError(t, err)
	missingPIDPlatform, err := epay.NewClient(&epay.Config{
		PartnerID: "", SignType: epay.SignTypeRSA,
		MerchantPrivateKey: platformPrivateKey, PlatformPublicKey: merchantPublicKey,
	}, "https://pay.example.com")
	require.NoError(t, err)
	missingPIDPaid, err := missingPIDPlatform.SignParams(paidFields)
	require.NoError(t, err)
	delete(missingPIDPaid, "pid")
	unsigned := maps.Clone(paid)
	delete(unsigned, "sign")

	assertEpayCallbacksVerifyBeforeSettlement(t, []epayCallbackCase{
		{name: "valid pending signed by platform", params: pending, validPending: true},
		{name: "tampered amount", params: tampered},
		{name: "signed with merchant key", params: merchantSigned},
		{name: "MD5 signature in RSA mode", params: md5Signed},
		{name: "mismatched partner id", params: otherMerchantPaid},
		{name: "missing partner id", params: missingPIDPaid},
		{name: "missing signature", params: unsigned},
	})

	// The same RSA callback races with another callback and an administrator
	// completion. All three must acknowledge success but credit only once.
	db := useEpayMatrixDatabase(t)
	user := model.User{Username: "rsa-payer", AffCode: "rsa-payer"}
	require.NoError(t, db.Create(&user).Error)
	orderRow := model.TopUp{UserId: user.Id, TradeNo: "order", Amount: 1, Money: 1, Currency: "CNY", PayAmount: "1.00", ExpectedQuota: 500000, PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending}
	require.NoError(t, db.Create(&orderRow).Error)
	callback := func() error {
		values := url.Values{}
		for key, value := range paid {
			values.Set(key, value)
		}
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/user/epay/notify", strings.NewReader(values.Encode()))
		ctx.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		EpayNotify(ctx)
		if recorder.Code != http.StatusOK || recorder.Body.String() != "success" {
			return fmt.Errorf("RSA callback failed: status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		return nil
	}
	start, results := make(chan struct{}), make(chan error, 3)
	for range 2 {
		go func() { <-start; results <- callback() }()
	}
	go func() { <-start; results <- model.ManualCompleteTopUp("order", "") }()
	close(start)
	for range 3 {
		require.NoError(t, <-results)
	}
	require.NoError(t, callback())
	require.NoError(t, db.First(&user, user.Id).Error)
	require.NoError(t, db.First(&orderRow, orderRow.Id).Error)
	assert.Equal(t, 500000, user.Quota)
	assert.Equal(t, 500000, orderRow.CreditedQuota)
	assert.Equal(t, common.TopUpStatusSuccess, orderRow.Status)
	var topupLogs int64
	require.NoError(t, db.Model(&model.Log{}).Where("user_id = ? AND type = ?", user.Id, model.LogTypeTopup).Count(&topupLogs).Error)
	assert.EqualValues(t, 1, topupLogs)
}

func TestEpayRSACallbackRejectsMismatchedOrMissingPartnerID(t *testing.T) {
	setupEpayCallbackTest(t)
	paymentSetting := operation_setting.GetPaymentSetting()
	merchantPrivateKey, merchantPublicKey := newEpayRSAKeyPairForTest(t)
	platformPrivateKey, platformPublicKey := newEpayRSAKeyPairForTest(t)
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeRSA
	paymentSetting.EpayMerchantPrivateKey = merchantPrivateKey
	paymentSetting.EpayPlatformPublicKey = platformPublicKey

	db := modelManagementDB(t, "sqlite", "")
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.Log{}, &model.AffiliateRecord{}, &model.TopUpBonusDecisionRecord{}, &model.TopUpBonusConfigVersion{}, &model.TopUpBonusUsageHourly{}, &model.SystemTask{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	user := model.User{Username: "rsa-pid-payer", AffCode: "rsa-pid-payer"}
	require.NoError(t, db.Create(&user).Error)
	orderRow := model.TopUp{
		UserId: user.Id, TradeNo: "rsa-pid-order", Amount: 1, Money: 1, Currency: "CNY",
		PayAmount: "1.00", ExpectedQuota: 500000, PaymentMethod: "alipay",
		PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(&orderRow).Error)

	paidFields := map[string]string{
		"type": "alipay", "money": "1.00", "name": "item",
		"out_trade_no": orderRow.TradeNo, "trade_status": epay.StatusTradeSuccess,
	}
	otherPlatform, err := epay.NewClient(&epay.Config{
		PartnerID: "other_merchant", SignType: epay.SignTypeRSA,
		MerchantPrivateKey: platformPrivateKey, PlatformPublicKey: merchantPublicKey,
	}, "https://pay.example.com")
	require.NoError(t, err)
	otherSigned, err := otherPlatform.SignParams(paidFields)
	require.NoError(t, err)

	missingPIDPlatform, err := epay.NewClient(&epay.Config{
		PartnerID: "", SignType: epay.SignTypeRSA,
		MerchantPrivateKey: platformPrivateKey, PlatformPublicKey: merchantPublicKey,
	}, "https://pay.example.com")
	require.NoError(t, err)
	missingPIDSigned, err := missingPIDPlatform.SignParams(paidFields)
	require.NoError(t, err)
	delete(missingPIDSigned, "pid")

	send := func(method string, params map[string]string) *httptest.ResponseRecorder {
		values := url.Values{}
		for key, value := range params {
			values.Set(key, value)
		}
		req := httptest.NewRequest(method, "/api/user/epay/notify?"+values.Encode(), nil)
		if method == http.MethodPost {
			req = httptest.NewRequest(method, "/api/user/epay/notify", strings.NewReader(values.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = req
		EpayNotify(ctx)
		return recorder
	}

	for _, tc := range []struct {
		name   string
		params map[string]string
	}{
		{"mismatched pid", otherSigned},
		{"missing pid", missingPIDSigned},
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(tc.name+"/"+method, func(t *testing.T) {
				recorder := send(method, tc.params)
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.Equal(t, "fail", recorder.Body.String())
				require.NoError(t, db.First(&user, user.Id).Error)
				require.NoError(t, db.First(&orderRow, orderRow.Id).Error)
				assert.Equal(t, 0, user.Quota)
				assert.Equal(t, common.TopUpStatusPending, orderRow.Status)
			})
		}
	}

	// Matching RSA partner ID settles the pending order once.
	ownPlatform, err := epay.NewClient(&epay.Config{
		PartnerID: "epay_id", SignType: epay.SignTypeRSA,
		MerchantPrivateKey: platformPrivateKey, PlatformPublicKey: merchantPublicKey,
	}, "https://pay.example.com")
	require.NoError(t, err)
	ownSigned, err := ownPlatform.SignParams(paidFields)
	require.NoError(t, err)
	recorder := send(http.MethodPost, ownSigned)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "success", recorder.Body.String())
	require.NoError(t, db.First(&user, user.Id).Error)
	require.NoError(t, db.First(&orderRow, orderRow.Id).Error)
	assert.Equal(t, 500000, user.Quota)
	assert.Equal(t, common.TopUpStatusSuccess, orderRow.Status)

	// MD5 mode keeps existing behavior even when callback pid differs or is omitted.
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeMD5
	operation_setting.EpayKey = "test-key"
	md5Order := model.TopUp{
		UserId: user.Id, TradeNo: "md5-pid-order", Amount: 1, Money: 1, Currency: "CNY",
		PayAmount: "1.00", ExpectedQuota: 500000, PaymentMethod: "alipay",
		PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(&md5Order).Error)
	md5Params := map[string]string{
		"type": "alipay", "money": "1.00", "name": "item",
		"out_trade_no": md5Order.TradeNo, "trade_status": epay.StatusTradeSuccess,
		"sign_type": "MD5",
		"sign":      epay.MD5String("money=1.00&name=item&out_trade_no=md5-pid-order&trade_status=TRADE_SUCCESS&type=alipay", "test-key"),
	}
	md5Recorder := send(http.MethodGet, md5Params)
	assert.Equal(t, http.StatusOK, md5Recorder.Code)
	assert.Equal(t, "success", md5Recorder.Body.String())
	require.NoError(t, db.First(&md5Order, md5Order.Id).Error)
	assert.Equal(t, common.TopUpStatusSuccess, md5Order.Status)
}

func TestUpdateOptionValidatesEpaySignSettings(t *testing.T) {
	useEpayMatrixDatabase(t)
	originalOptionMap := common.OptionMap
	paymentSetting := operation_setting.GetPaymentSetting()
	originalSignType := paymentSetting.EpaySignType
	originalMerchantPrivateKey := paymentSetting.EpayMerchantPrivateKey
	originalPlatformPublicKey := paymentSetting.EpayPlatformPublicKey
	t.Cleanup(func() {
		common.OptionMap = originalOptionMap
		paymentSetting.EpaySignType = originalSignType
		paymentSetting.EpayMerchantPrivateKey = originalMerchantPrivateKey
		paymentSetting.EpayPlatformPublicKey = originalPlatformPublicKey
	})
	// A site upgraded from an MD5-only release has no saved RSA settings.
	common.OptionMap = map[string]string{
		operation_setting.EpaySignTypeOptionKey:           operation_setting.EpaySignTypeMD5,
		operation_setting.EpayMerchantPrivateKeyOptionKey: "",
		operation_setting.EpayPlatformPublicKeyOptionKey:  "",
	}
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeMD5
	paymentSetting.EpayMerchantPrivateKey = ""
	paymentSetting.EpayPlatformPublicKey = ""
	signTypeKey := operation_setting.EpaySignTypeOptionKey
	privateKeyKey := operation_setting.EpayMerchantPrivateKeyOptionKey
	publicKeyKey := operation_setting.EpayPlatformPublicKeyOptionKey
	merchantPrivateKey, _ := newEpayRSAKeyPairForTest(t)
	_, platformPublicKey := newEpayRSAKeyPairForTest(t)
	const privateKeyError = "The Epay merchant private key is missing or invalid"
	const publicKeyError = "The Epay platform public key is missing or invalid"

	steps := []struct {
		name      string
		key       string
		value     string
		wantError string
	}{
		{"unknown signature type", signTypeKey, "SHA1", "Epay signature type must be MD5 or RSA"},
		{"RSA before keys are saved", signTypeKey, "RSA", privateKeyError},
		{"malformed private key", privateKeyKey, "not a key", privateKeyError},
		{"public key in the private key field", privateKeyKey, platformPublicKey, privateKeyError},
		{"save private key", privateKeyKey, merchantPrivateKey, ""},
		{"RSA before the public key is saved", signTypeKey, "RSA", publicKeyError},
		{"private key in the public key field", publicKeyKey, merchantPrivateKey, publicKeyError},
		{"save public key", publicKeyKey, platformPublicKey, ""},
		{"switch to RSA", signTypeKey, "RSA", ""},
		{"clear private key while RSA is active", privateKeyKey, "", privateKeyError},
		{"switch back to MD5", signTypeKey, "MD5", ""},
	}
	for _, step := range steps {
		err := model.UpdateOption(step.key, step.value)
		if step.wantError == "" {
			require.NoError(t, err, step.name)
			continue
		}
		require.Error(t, err, step.name)
		assert.Equal(t, step.wantError, err.Error(), step.name)
	}
	assert.Equal(t, operation_setting.EpaySignTypeMD5, paymentSetting.EpaySignType)
	assert.Equal(t, merchantPrivateKey, paymentSetting.EpayMerchantPrivateKey)
	assert.Equal(t, platformPublicKey, paymentSetting.EpayPlatformPublicKey)

	// The private key is never sent back to the settings page; the public key may be.
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
	GetOptions(context)
	var response struct {
		Success bool           `json:"success"`
		Data    []model.Option `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	returned := make(map[string]string, len(response.Data))
	for _, option := range response.Data {
		returned[option.Key] = option.Value
	}
	assert.Equal(t, operation_setting.EpaySignTypeMD5, returned[signTypeKey])
	assert.Equal(t, platformPublicKey, returned[publicKeyKey])
	assert.NotContains(t, returned, privateKeyKey)
}

func TestEpayRSAModeCreatesOrdersServerSide(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupEpayCallbackTest(t)

	oldPrice, oldMin, oldQuota := operation_setting.Price, operation_setting.MinTopUp, common.QuotaPerUnit
	t.Cleanup(func() {
		operation_setting.Price, operation_setting.MinTopUp, common.QuotaPerUnit = oldPrice, oldMin, oldQuota
	})
	operation_setting.Price = 1
	operation_setting.MinTopUp = 1
	common.QuotaPerUnit = 500000

	merchantPriv, merchantPub := newEpayRSAKeyPairForTest(t)
	platformPriv, platformPub := newEpayRSAKeyPairForTest(t)
	paymentSetting := operation_setting.GetPaymentSetting()
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeRSA
	paymentSetting.EpayMerchantPrivateKey = merchantPriv
	paymentSetting.EpayPlatformPublicKey = platformPub

	platformClient, err := epay.NewClient(&epay.Config{
		PartnerID:          "epay_id",
		SignType:           epay.SignTypeRSA,
		MerchantPrivateKey: platformPriv,
		PlatformPublicKey:  merchantPub,
	}, "https://pay.example.com")
	require.NoError(t, err)

	mode := "ok"
	var requestCount int
	var settled string
	var mu sync.Mutex
	var seenPath string
	var seenForm map[string]string
	const expectedJumpURL = "https://pay.example.com/pay/submit/202612310001/?from=epay"

	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requestCount++
		seenPath = r.URL.Path
		if mode == "timeout" {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		if mode == "redirect" {
			http.Redirect(w, r, "https://attacker.example/api/pay/refund", http.StatusTemporaryRedirect)
			return
		}
		if mode == "drop" {
			if hijacker, ok := w.(http.Hijacker); ok {
				conn, _, hErr := hijacker.Hijack()
				if hErr == nil {
					_ = conn.Close()
					return
				}
			}
			return
		}
		if !assert.NoError(t, r.ParseForm()) {
			return
		}
		seenForm = make(map[string]string, len(r.PostForm))
		for key := range r.PostForm {
			seenForm[key] = r.PostForm.Get(key)
		}
		verified, vErr := platformClient.Verify(seenForm)
		if !assert.NoError(t, vErr) {
			return
		}
		assert.True(t, verified.VerifyStatus)
		assert.Equal(t, "jump", seenForm["method"])
		assert.NotEmpty(t, seenForm["clientip"])

		respFields := map[string]string{
			"code":     "0",
			"trade_no": "202612310001",
			"pay_type": "jump",
			"pay_info": expectedJumpURL,
		}
		switch mode {
		case "early":
			settled = seenForm["out_trade_no"]
			var row model.TopUp
			if !assert.NoError(t, model.DB.Where("trade_no = ?", settled).First(&row).Error) {
				return
			}
			assert.Equal(t, common.TopUpStatusPending, row.Status)
			assert.Positive(t, row.ExpectedQuota)
			assert.Equal(t, "2.00", seenForm["money"])
			frozen, parseErr := decimal.NewFromString(row.PayAmount)
			if !assert.NoError(t, parseErr) {
				return
			}
			assert.True(t, frozen.Equal(decimal.NewFromInt(2)))
			_, creditErr := model.RechargeEpay(settled, "alipay", "127.0.0.1", row.PayAmount)
			assert.NoError(t, creditErr)
			respFields["code"] = "-1"
		case "null_code", "object_code", "empty_code", "boolean_code":
			var code any
			switch mode {
			case "object_code":
				code = map[string]any{}
			case "empty_code":
				code = ""
			case "boolean_code":
				code = false
			}
			payload, marshalErr := common.Marshal(map[string]any{"code": code})
			if assert.NoError(t, marshalErr) {
				_, _ = w.Write(payload)
			}
			return
		case "bad_code":
			respFields["code"] = "-1"
			respFields["msg"] = "gateway rejected"
		case "bad_pay_type":
			respFields["pay_type"] = "qrcode"
		case "bad_url":
			respFields["pay_info"] = "javascript:alert(1)"
		}

		signer := platformClient
		if mode == "bad_pid" {
			signer, err = epay.NewClient(&epay.Config{
				PartnerID:          "9999",
				SignType:           epay.SignTypeRSA,
				MerchantPrivateKey: platformPriv,
				PlatformPublicKey:  merchantPub,
			}, "https://pay.example.com")
			if !assert.NoError(t, err) {
				return
			}
		}
		signed, sErr := signer.SignParams(respFields)
		if !assert.NoError(t, sErr) {
			return
		}
		if mode == "missing" {
			delete(signed, "sign")
		}
		if mode == "bad_sig" {
			signed["sign"] = "invalid-signature"
		}
		payload, mErr := common.Marshal(signed)
		if !assert.NoError(t, mErr) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	defer gateway.Close()
	operation_setting.PayAddress = gateway.URL

	db := useEpayMatrixDatabase(t)
	user := model.User{Username: "epay_rsa_user", AffCode: "gateway"}
	require.NoError(t, db.Create(&user).Error)
	callTopUp := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("id", user.Id)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/user/pay", strings.NewReader(`{"amount":2,"payment_method":"alipay"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.RemoteAddr = "203.0.113.10:12345"
		RequestEpay(c)
		mu.Lock()
		defer mu.Unlock()
		return rec
	}
	var payResp struct {
		Message string            `json:"message"`
		URL     string            `json:"url"`
		Data    map[string]string `json:"data"`
	}

	// Probe reuses the saved private key and never returns a checkout link.
	for _, tc := range []struct{ variant, code string }{{"ok", ""}, {"missing", "missing_signature"}, {"bad_sig", "invalid_signature"}, {"bad_pid", "gateway"}, {"bad_url", "gateway"}, {"bad_code", "gateway"}, {"drop", "transport"}, {"timeout", "transport"}} {
		mu.Lock()
		mode = tc.variant
		before := requestCount
		mu.Unlock()
		body, e := common.Marshal(gin.H{"pay_address": gateway.URL, "epay_id": "epay_id", "epay_sign_type": "RSA", "epay_platform_public_key": platformPub, "payment_method": "alipay", "min_topup": 2, "price": 1.25})
		require.NoError(t, e)
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/option/epay/probe", strings.NewReader(string(body)))
		ProbeEpaySettings(ctx)
		var got struct {
			Success bool
			Code    string
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &got))
		assert.Equal(t, tc.code == "", got.Success, tc.variant)
		assert.Equal(t, tc.code, got.Code, tc.variant)
		assert.NotContains(t, rec.Body.String(), expectedJumpURL)
		assert.NotContains(t, rec.Body.String(), "gateway rejected")
		mu.Lock()
		assert.Equal(t, before+1, requestCount)
		if tc.code == "" {
			assert.True(t, strings.HasPrefix(seenForm["out_trade_no"], "PROBE"))
			assert.Equal(t, "2.50", seenForm["money"])
		}
		mu.Unlock()
	}
	var count int64
	require.NoError(t, db.Model(&model.TopUp{}).Count(&count).Error)
	require.Zero(t, count)
	mu.Lock()
	mode = "ok"
	mu.Unlock()
	// Wallet top-up RSA checkout returns only the verified jump URL and empty params.
	rec := callTopUp()
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "/api/pay/create", seenPath)
	assert.Equal(t, "203.0.113.10", seenForm["clientip"])
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &payResp))
	assert.Equal(t, "success", payResp.Message)
	assert.Equal(t, expectedJumpURL, payResp.URL)
	assert.Empty(t, payResp.Data)
	var latestTopUp model.TopUp
	require.NoError(t, db.Last(&latestTopUp).Error)
	assert.Equal(t, common.TopUpStatusPending, latestTopUp.Status)

	// Definite gateway failures mark top-up orders failed.
	for _, failMode := range []string{"bad_sig", "bad_code", "bad_pay_type", "bad_url", "bad_pid", "redirect"} {
		t.Run("definite_failure/"+failMode, func(t *testing.T) {
			mu.Lock()
			mode = failMode
			mu.Unlock()
			rec := callTopUp()
			assert.Contains(t, rec.Body.String(), `"message":"error"`)
			var failedTopUp model.TopUp
			require.NoError(t, db.Last(&failedTopUp).Error)
			assert.Equal(t, common.TopUpStatusFailed, failedTopUp.Status)
		})
	}

	// An unreadable outcome must not prevent a later verified callback.
	for _, variant := range []string{"drop", "timeout", "null_code", "object_code", "empty_code", "boolean_code"} {
		t.Run("uncertain/"+variant, func(t *testing.T) {
			mu.Lock()
			mode = variant
			mu.Unlock()
			rec := callTopUp()
			assert.Contains(t, rec.Body.String(), `"message":"error"`)
			var pending model.TopUp
			require.NoError(t, db.Last(&pending).Error)
			require.Equal(t, common.TopUpStatusPending, pending.Status)
			if variant == "null_code" {
				duplicate, err := model.RechargeEpay(pending.TradeNo, "alipay", "127.0.0.1", pending.PayAmount)
				require.NoError(t, err)
				require.False(t, duplicate)
			}
		})
	}

	// A callback may settle the frozen order before the create response arrives.
	mu.Lock()
	mode = "early"
	mu.Unlock()
	rec = callTopUp()
	require.Contains(t, rec.Body.String(), `"message":"error"`)
	var credited model.TopUp
	require.NoError(t, db.Where("trade_no = ?", settled).First(&credited).Error)
	require.Equal(t, common.TopUpStatusSuccess, credited.Status)
	duplicate, err := model.RechargeEpay(settled, "alipay", "127.0.0.1", credited.PayAmount)
	require.NoError(t, err)
	require.True(t, duplicate)
	mu.Lock()
	mode = "ok"
	beforeCount := requestCount
	mu.Unlock()
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeMD5
	operation_setting.EpayKey = "md5-fixture"
	rec = callTopUp()
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &payResp))
	require.NotEmpty(t, payResp.Data["sign"])
	require.Equal(t, "MD5", payResp.Data["sign_type"])
	assert.Equal(t, beforeCount, requestCount)
	paymentSetting.EpaySignType = operation_setting.EpaySignTypeRSA
	paymentSetting.ComplianceConfirmed = false
	rec = callTopUp()
	assert.Contains(t, rec.Body.String(), `"message":"error"`)
	assert.Equal(t, beforeCount, requestCount)

	paymentSetting.ComplianceConfirmed = true
	operation_setting.PayMethods = nil
	rec = callTopUp()
	assert.Contains(t, rec.Body.String(), `"message":"error"`)
	assert.Equal(t, beforeCount, requestCount)
}
