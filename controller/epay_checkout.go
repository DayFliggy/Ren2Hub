package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const (
	epayRSACreatePath       = "/api/pay/create"
	epayRSARequestTimeout   = 30 * time.Second
	epayRSAMaxResponseBytes = 1 << 20 // 1 MiB
)

var (
	errEpayRejected                 = errors.New("epay gateway rejected order")
	errEpayCreateOutcomeUncertain   = errors.New("epay create order outcome uncertain")
	errEpayResponseMissingSignature = errors.New("epay: response missing signature")
)

func isEpayRSAClient(client *epay.Client) bool {
	return client != nil && client.Config != nil && strings.EqualFold(client.Config.SignType, epay.SignTypeRSA)
}

func startEpayPurchase(ctx context.Context, client *epay.Client, args *epay.PurchaseArgs, clientIP string) (string, map[string]string, error) {
	if client == nil || !validEpayURL(client.BaseUrl) || args == nil || !validEpayURL(args.NotifyUrl) || !validEpayURL(args.ReturnUrl) {
		return "", nil, errEpayConfig
	}
	if !isEpayRSAClient(client) {
		return client.Purchase(args)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	clientIP = strings.TrimSpace(clientIP)
	if clientIP == "" {
		clientIP = "127.0.0.1"
	}
	signedParams, err := client.SignParams(map[string]string{
		"type":         args.Type,
		"out_trade_no": args.ServiceTradeNo,
		"notify_url":   args.NotifyUrl.String(),
		"return_url":   args.ReturnUrl.String(),
		"name":         args.Name,
		"money":        args.Money,
		"device":       string(args.Device),
		"method":       "jump",
		"clientip":     clientIP,
	})
	if err != nil {
		return "", nil, errEpayConfig
	}

	createURL := *client.BaseUrl
	createURL.Path = path.Join(createURL.Path, epayRSACreatePath)
	createURL.RawPath = ""
	createURL.RawQuery = ""
	createURL.Fragment = ""

	form := url.Values{}
	for key, value := range signedParams {
		form.Set(key, value)
	}

	reqCtx, cancel := context.WithTimeout(ctx, epayRSARequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, createURL.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return "", nil, errEpayConfig
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	httpClient := &http.Client{
		Timeout: epayRSARequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", nil, errEpayCreateOutcomeUncertain
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout {
		return "", nil, errEpayCreateOutcomeUncertain
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("epay create order returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, epayRSAMaxResponseBytes+1))
	if err != nil {
		return "", nil, errEpayCreateOutcomeUncertain
	}
	if len(body) > epayRSAMaxResponseBytes {
		return "", nil, errEpayCreateOutcomeUncertain
	}

	var raw map[string]common.RawMessage
	if common.Unmarshal(body, &raw) != nil {
		return "", nil, errEpayCreateOutcomeUncertain
	}
	// Only an explicit nonzero gateway code can rule out a later payment.
	code := common.JsonRawMessageToString(raw["code"])
	if code != "0" {
		if n, err := strconv.ParseInt(code, 10, 64); err != nil || n == 0 {
			return "", nil, errEpayCreateOutcomeUncertain
		}
		return "", nil, errEpayRejected
	}
	if strings.TrimSpace(common.JsonRawMessageToString(raw["sign"])) == "" {
		return "", nil, errEpayResponseMissingSignature
	}
	fields, err := client.VerifyResponse(body)
	if err != nil {
		return "", nil, epay.ErrInvalidSignature
	}
	if pid, present := fields["pid"]; present && pid != client.Config.PartnerID {
		return "", nil, errors.New("epay create order partner id mismatch")
	}
	if id := fields["out_trade_no"]; id != "" && id != args.ServiceTradeNo {
		return "", nil, errors.New("epay order mismatch")
	}
	payType := strings.TrimSpace(fields["pay_type"])
	if !strings.EqualFold(payType, "jump") {
		return "", nil, errors.New("epay create order returned unsupported payment type")
	}
	payInfo := strings.TrimSpace(fields["pay_info"])
	parsedPayURL, err := url.Parse(payInfo)
	if err != nil || !validEpayURL(parsedPayURL) {
		return "", nil, errors.New("epay create order returned invalid payment URL")
	}
	return payInfo, map[string]string{}, nil
}

var errEpayConfig = errors.New("invalid epay configuration")

func validEpayURL(u *url.URL) bool {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "\\") {
		return false
	}
	if port := u.Port(); port != "" {
		p, e := strconv.ParseUint(port, 10, 16)
		return e == nil && p > 0
	}
	return true
}

// Do not return raw gateway errors, request signatures or checkout links from a probe.
func epayErrorCode(err error) string {
	switch {
	case errors.Is(err, errEpayConfig):
		return "configuration"
	case errors.Is(err, errEpayCreateOutcomeUncertain):
		return "transport"
	case errors.Is(err, errEpayResponseMissingSignature):
		return "missing_signature"
	case errors.Is(err, epay.ErrInvalidSignature):
		return "invalid_signature"
	default:
		return "gateway"
	}
}

func probeError(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"success": false, "message": "Epay configuration probe failed", "code": epayErrorCode(err)})
}

// ProbeEpaySettings verifies that an Epay RSA configuration can create a valid
// payment jump URL before saving settings. No local order is persisted.
func ProbeEpaySettings(c *gin.Context) {
	var req struct {
		PayAddress             string  `json:"pay_address"`
		EpayId                 string  `json:"epay_id"`
		EpaySignType           string  `json:"epay_sign_type"`
		EpayMerchantPrivateKey string  `json:"epay_merchant_private_key"`
		EpayPlatformPublicKey  string  `json:"epay_platform_public_key"`
		CustomCallbackAddress  string  `json:"custom_callback_address"`
		PaymentMethod          string  `json:"payment_method"`
		MinTopUp               float64 `json:"min_topup"`
		Price                  float64 `json:"price"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		probeError(c, errEpayConfig)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.EpaySignType), operation_setting.EpaySignTypeRSA) {
		probeError(c, errEpayConfig)
		return
	}
	payAddress := strings.TrimRight(strings.TrimSpace(req.PayAddress), "/")
	epayId := strings.TrimSpace(req.EpayId)
	paymentMethod := strings.TrimSpace(req.PaymentMethod)
	if payAddress == "" || epayId == "" || paymentMethod == "" {
		probeError(c, errEpayConfig)
		return
	}

	privateKey := strings.TrimSpace(req.EpayMerchantPrivateKey)
	if privateKey == "" {
		common.OptionMapRWMutex.RLock()
		privateKey = operation_setting.GetPaymentSetting().EpayMerchantPrivateKey
		common.OptionMapRWMutex.RUnlock()
	}
	publicKey := strings.TrimSpace(req.EpayPlatformPublicKey)

	client, err := epay.NewClient(&epay.Config{
		PartnerID:          epayId,
		SignType:           epay.SignTypeRSA,
		MerchantPrivateKey: privateKey,
		PlatformPublicKey:  publicKey,
	}, payAddress)
	if err != nil || !validEpayURL(client.BaseUrl) {
		probeError(c, errEpayConfig)
		return
	}
	callbackBase := strings.TrimRight(strings.TrimSpace(req.CustomCallbackAddress), "/")
	if callbackBase == "" {
		callbackBase = strings.TrimRight(strings.TrimSpace(system_setting.ServerAddress), "/")
	}
	if callbackBase == "" {
		probeError(c, errEpayConfig)
		return
	}
	notifyUrl, err := url.Parse(common.JoinBaseURLAndRequestPath(callbackBase, "/api/user/epay/notify"))
	if err != nil || notifyUrl.Host == "" {
		probeError(c, errEpayConfig)
		return
	}
	returnUrl, _ := url.Parse(common.JoinBaseURLAndRequestPath(callbackBase, "/usage-logs"))

	// MinTopUp is persisted in price units even when the wallet displays tokens.
	if req.MinTopUp < 0 || req.Price <= 0 || math.Trunc(req.MinTopUp) != req.MinTopUp {
		probeError(c, errEpayConfig)
		return
	}
	probeMoney := decimal.NewFromFloat(max(1, req.MinTopUp)).Mul(decimal.NewFromFloat(req.Price)).Round(2)
	if !probeMoney.IsPositive() {
		probeError(c, errEpayConfig)
		return
	}
	_, _, err = startEpayPurchase(c.Request.Context(), client, &epay.PurchaseArgs{
		Type:           paymentMethod,
		ServiceTradeNo: fmt.Sprintf("PROBE%s%d", common.GetRandomString(6), time.Now().Unix()),
		Name:           "EpayProbe",
		Money:          probeMoney.StringFixed(2),
		Device:         epay.PC,
		NotifyUrl:      notifyUrl,
		ReturnUrl:      returnUrl,
	}, c.ClientIP())
	if err != nil {
		probeError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
