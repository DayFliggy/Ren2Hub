package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/QuantumNous/new-api/pluginkit"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

const (
	maxUpstreamLogoURLLen        = 2048
	maxUpstreamLogoInputDataLen  = 512 * 1024
	maxUpstreamLogoStoredDataLen = 64 * 1024
	maxUpstreamLogoFetchBytes    = 512 * 1024
	maxUpstreamLogoHTMLBytes     = 256 * 1024
	maxUpstreamLogoImageDim      = 4096
	maxUpstreamLogoImagePixels   = 4096 * 4096
	upstreamLogoTargetDim        = 96
	upstreamLogoSmallDataLen     = 16384
	upstreamLogoBudget           = 5 * time.Second
	upstreamLogoRequestTimeout   = 2500 * time.Millisecond
	maxUpstreamLogoRedirects     = 3
)

var allowedUpstreamLogoDataPrefixes = []struct {
	prefix    string
	mediaType string
	base64    bool
}{
	{"data:image/png;base64,", "image/png", true},
	{"data:image/jpeg;base64,", "image/jpeg", true},
	{"data:image/jpg;base64,", "image/jpeg", true},
	{"data:image/webp;base64,", "image/webp", true},
	{"data:image/gif;base64,", "image/gif", true},
	{"data:image/x-icon;base64,", "image/x-icon", true},
	{"data:image/vnd.microsoft.icon;base64,", "image/x-icon", true},
	{"data:image/svg+xml;base64,", "image/svg+xml", true},
	{"data:image/svg+xml;utf8,", "image/svg+xml", false},
	{"data:image/svg+xml;charset=utf-8,", "image/svg+xml", false},
	{"data:image/svg+xml,", "image/svg+xml", false},
}

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func isNumericIPv4Variant(host string) bool {
	// Reject decimal/hex/octal single-number or shorthand IPv4 hosts such as
	// 2130706433, 0x7f000001, 0177.0.0.1, or 127.1 that clients may resolve
	// as loopback/private addresses even though net.ParseIP rejects them.
	if host == "" {
		return false
	}
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return false
	}
	allNumeric := true
	for _, part := range parts {
		if part == "" {
			return true
		}
		if strings.HasPrefix(part, "0x") || strings.HasPrefix(part, "0X") {
			if _, err := strconv.ParseUint(part[2:], 16, 64); err != nil {
				allNumeric = false
				break
			}
			continue
		}
		if _, err := strconv.ParseUint(part, 0, 64); err != nil {
			allNumeric = false
			break
		}
	}
	return allNumeric
}

func isDisallowedLogoHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(strings.TrimSuffix(host, ".")))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if strings.ContainsAny(h, "%@\\/") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			// Also block CGNAT 100.64.0.0/10.
			if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
				return true
			}
		}
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
	}
	return isNumericIPv4Variant(h)
}

func sameLogoOrigin(baseURL string, target *url.URL) bool {
	base, err := url.Parse(baseURL)
	if err != nil || !base.IsAbs() {
		return false
	}
	return strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
}

func normalizeUpstreamLogoDataURI(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "<svg") || strings.HasPrefix(trimmed, "<?xml") {
		if len(trimmed) > maxUpstreamLogoInputDataLen {
			return ""
		}
		return normalizeUpstreamLogoBytes("image/svg+xml", []byte(trimmed))
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "data:") || len(trimmed) > maxUpstreamLogoInputDataLen {
		return ""
	}
	for _, entry := range allowedUpstreamLogoDataPrefixes {
		if !strings.HasPrefix(lower, entry.prefix) {
			continue
		}
		payload := trimmed[len(entry.prefix):]
		if payload == "" {
			return ""
		}
		var decoded []byte
		var err error
		if entry.base64 {
			decoded, err = base64.StdEncoding.DecodeString(payload)
		} else {
			unescaped, uerr := url.PathUnescape(payload)
			err = uerr
			decoded = []byte(unescaped)
		}
		if err != nil || len(decoded) == 0 {
			return ""
		}
		return normalizeUpstreamLogoBytes(entry.mediaType, decoded)
	}
	return ""
}

func normalizeUpstreamLogoBytes(contentType string, raw []byte) string {
	if len(raw) == 0 || len(raw) > maxUpstreamLogoFetchBytes {
		return ""
	}
	mediaType := ""
	if contentType != "" {
		if parsed, _, err := mime.ParseMediaType(contentType); err == nil {
			mediaType = strings.ToLower(strings.TrimSpace(parsed))
		}
	}
	trimmed := bytes.TrimSpace(raw)
	if mediaType == "image/svg+xml" || looksLikeSVG(trimmed) {
		return normalizeUpstreamSVG(trimmed)
	}
	if isICOBytes(raw) {
		return normalizeUpstreamICO(raw)
	}
	return normalizeUpstreamRaster(raw)
}

func looksLikeSVG(trimmed []byte) bool {
	if len(trimmed) == 0 {
		return false
	}
	lower := bytes.ToLower(trimmed[:min(len(trimmed), 256)])
	if bytes.HasPrefix(lower, []byte("<svg")) {
		return true
	}
	if bytes.HasPrefix(lower, []byte("<?xml")) && bytes.Contains(bytes.ToLower(trimmed[:min(len(trimmed), 1024)]), []byte("<svg")) {
		return true
	}
	return false
}

func validateUpstreamSVG(trimmed []byte) error {
	if err := pluginkit.ValidateIconImage("image/svg+xml", trimmed); err != nil {
		return err
	}
	decoder := xml.NewDecoder(bytes.NewReader(trimmed))
	styleDepth := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch element := token.(type) {
		case xml.StartElement:
			local := strings.ToLower(element.Name.Local)
			switch local {
			case "script", "foreignobject", "iframe", "object", "embed", "applet", "audio", "video", "image", "feimage", "a", "handler", "animate", "set", "animatetransform", "animatemotion":
				return errors.New("disallowed svg element")
			case "style":
				styleDepth++
			}
			for _, attr := range element.Attr {
				if attr.Name.Space == "xmlns" || (attr.Name.Space == "" && attr.Name.Local == "xmlns") {
					continue
				}
				attrLocal := strings.ToLower(attr.Name.Local)
				if local == "use" && (attrLocal == "href" || attrLocal == "xlink:href") {
					if !strings.HasPrefix(strings.TrimSpace(attr.Value), "#") {
						return errors.New("external svg use reference")
					}
				}
				if svgAttrContainsUnsafeRef(attr.Value) {
					return errors.New("unsafe svg attribute reference")
				}
			}
		case xml.EndElement:
			if strings.ToLower(element.Name.Local) == "style" && styleDepth > 0 {
				styleDepth--
			}
		case xml.CharData:
			if styleDepth > 0 && svgAttrContainsUnsafeRef(string(element)) {
				return errors.New("unsafe svg style reference")
			}
		}
	}
	return nil
}

func svgAttrContainsUnsafeRef(value string) bool {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, value)
	return strings.Contains(compact, "javascript:") ||
		strings.Contains(compact, "vbscript:") ||
		strings.Contains(compact, "data:") ||
		strings.Contains(compact, "http://") ||
		strings.Contains(compact, "https://") ||
		strings.Contains(compact, "//") ||
		strings.Contains(compact, "@import") ||
		strings.Contains(compact, "expression(")
}

func normalizeUpstreamSVG(trimmed []byte) string {
	if len(trimmed) == 0 {
		return ""
	}
	if err := validateUpstreamSVG(trimmed); err != nil {
		return ""
	}
	out := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(trimmed)
	if len(out) > maxUpstreamLogoStoredDataLen {
		return ""
	}
	return out
}

func isICOBytes(raw []byte) bool {
	return len(raw) >= 22 && raw[0] == 0 && raw[1] == 0 && raw[2] == 1 && raw[3] == 0
}

func normalizeUpstreamICO(raw []byte) string {
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if count <= 0 || count > 64 || 6+count*16 > len(raw) {
		return ""
	}
	var bestPNG []byte
	bestDim := 0
	hasValidDIB := false
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(raw[off])
		if w == 0 {
			w = 256
		}
		h := int(raw[off+1])
		if h == 0 {
			h = 256
		}
		size := int(binary.LittleEndian.Uint32(raw[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(raw[off+12 : off+16]))
		if size <= 0 || imgOff < 6+count*16 || imgOff+size > len(raw) {
			return ""
		}
		slice := raw[imgOff : imgOff+size]
		if bytes.HasPrefix(slice, pngMagic) {
			dim := max(w, h)
			if bestPNG == nil || betterIconDim(dim, bestDim) {
				bestPNG = slice
				bestDim = dim
			}
		} else if size >= 40 && binary.LittleEndian.Uint32(slice[:4]) == 40 {
			hasValidDIB = true
		}
	}
	if bestPNG != nil {
		if out := normalizeUpstreamRaster(bestPNG); out != "" {
			return out
		}
	}
	if !hasValidDIB {
		return ""
	}
	out := "data:image/x-icon;base64," + base64.StdEncoding.EncodeToString(raw)
	if len(out) > maxUpstreamLogoStoredDataLen {
		return ""
	}
	return out
}

func betterIconDim(candidate, current int) bool {
	// Prefer the smallest frame >= 64px for crisp icons without unnecessary downscaling.
	if candidate >= 64 && current >= 64 {
		return candidate < current
	}
	if candidate >= 64 {
		return true
	}
	if current >= 64 {
		return false
	}
	return candidate > current
}

func normalizeUpstreamRaster(raw []byte) string {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxUpstreamLogoImageDim || cfg.Height > maxUpstreamLogoImageDim ||
		int64(cfg.Width)*int64(cfg.Height) > maxUpstreamLogoImagePixels {
		return ""
	}
	mimeType := ""
	switch format {
	case "png":
		mimeType = "image/png"
	case "jpeg":
		mimeType = "image/jpeg"
	case "gif":
		mimeType = "image/gif"
	case "webp":
		mimeType = "image/webp"
	default:
		return ""
	}
	if cfg.Width <= upstreamLogoTargetDim && cfg.Height <= upstreamLogoTargetDim {
		direct := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
		if len(direct) <= upstreamLogoSmallDataLen {
			return direct
		}
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	for _, maxDim := range []int{upstreamLogoTargetDim, 64} {
		encoded := encodeScaledPNGDataURI(src, maxDim)
		if encoded != "" && len(encoded) <= maxUpstreamLogoStoredDataLen {
			return encoded
		}
	}
	return ""
}

func encodeScaledPNGDataURI(src image.Image, maxDim int) string {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	dstW, dstH := w, h
	if w > maxDim || h > maxDim {
		if w >= h {
			dstW = maxDim
			dstH = max(1, (h*maxDim+w/2)/w)
		} else {
			dstH = maxDim
			dstW = max(1, (w*maxDim+h/2)/h)
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, dst); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// sanitizeUpstreamSiteLogo validates and resolves an upstream-reported site logo
// without performing network I/O. Remote URLs returned directly to browsers must
// stay on the configured upstream origin itself (or be a validated compact image
// or sanitized SVG data URI); cross-origin URLs, non-standard ports,
// private/loopback/numeric-variant hosts, unsafe SVGs, and script schemes are rejected.
func sanitizeUpstreamSiteLogo(baseURL, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(trimmed, "<svg") || strings.HasPrefix(trimmed, "<?xml") {
		return normalizeUpstreamLogoDataURI(trimmed)
	}
	if len(trimmed) > maxUpstreamLogoURLLen {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if !parsed.IsAbs() {
		base, baseErr := url.Parse(baseURL)
		if baseErr != nil || !base.IsAbs() {
			return ""
		}
		parsed = base.ResolveReference(parsed)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	if parsed.Host == "" || parsed.User != nil {
		return ""
	}
	if port := parsed.Port(); port != "" && port != "80" && port != "443" {
		return ""
	}
	if isDisallowedLogoHost(parsed.Hostname()) {
		return ""
	}
	if !sameLogoOrigin(baseURL, parsed) {
		return ""
	}
	out := parsed.String()
	if len(out) > maxUpstreamLogoURLLen {
		return ""
	}
	return out
}

func resolveUpstreamLogoFetchURL(baseURL, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxUpstreamLogoURLLen {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if !parsed.IsAbs() {
		base, baseErr := url.Parse(baseURL)
		if baseErr != nil || !base.IsAbs() {
			return ""
		}
		parsed = base.ResolveReference(parsed)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	if parsed.Host == "" || parsed.User != nil {
		return ""
	}
	if !sameLogoOrigin(baseURL, parsed) {
		if port := parsed.Port(); port != "" && port != "80" && port != "443" {
			return ""
		}
		if isDisallowedLogoHost(parsed.Hostname()) {
			return ""
		}
	}
	out := parsed.String()
	if len(out) > maxUpstreamLogoURLLen {
		return ""
	}
	return out
}

func (a *upstreamAdapter) logoHTTPClient() *http.Client {
	var transport http.RoundTripper
	if a.client != nil {
		transport = a.client.Transport
	}
	return &http.Client{
		Transport: transport,
		Timeout:   upstreamLogoRequestTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxUpstreamLogoRedirects || req.URL == nil {
				return http.ErrUseLastResponse
			}
			if (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Host == "" || req.URL.User != nil {
				return http.ErrUseLastResponse
			}
			if !sameLogoOrigin(a.baseURL, req.URL) {
				if port := req.URL.Port(); port != "" && port != "80" && port != "443" {
					return http.ErrUseLastResponse
				}
				if isDisallowedLogoHost(req.URL.Hostname()) {
					return http.ErrUseLastResponse
				}
			}
			return nil
		},
	}
}

func (a *upstreamAdapter) fetchLogoResource(ctx context.Context, client *http.Client, targetURL, accept string, limit int64) (body []byte, contentType, finalURL string, ok bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", "", false
	}
	req.Header.Set("User-Agent", "Ren2Hub-Upstream/1.0")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, "", "", false
	}
	resolved := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		resolved = resp.Request.URL.String()
	}
	return data, resp.Header.Get("Content-Type"), resolved, true
}

func extractHTMLIconCandidates(pageURL string, htmlBytes []byte) []string {
	z := html.NewTokenizer(bytes.NewReader(htmlBytes))
	var tier1, tier2, tier3 []string
	for tokens := 0; tokens < 600; tokens++ {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt == html.EndTagToken {
			name, _ := z.TagName()
			if bytes.EqualFold(name, []byte("head")) {
				break
			}
			continue
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if bytes.EqualFold(name, []byte("body")) {
			break
		}
		if !bytes.EqualFold(name, []byte("link")) || !hasAttr {
			continue
		}
		var rel, href, typ string
		for {
			k, v, more := z.TagAttr()
			switch {
			case bytes.EqualFold(k, []byte("rel")):
				rel = string(v)
			case bytes.EqualFold(k, []byte("href")):
				href = strings.TrimSpace(string(v))
			case bytes.EqualFold(k, []byte("type")):
				typ = strings.ToLower(strings.TrimSpace(string(v)))
			}
			if !more {
				break
			}
		}
		if href == "" {
			continue
		}
		isIcon, isApple := false, false
		for _, token := range strings.Fields(strings.ToLower(rel)) {
			if token == "icon" {
				isIcon = true
			} else if token == "apple-touch-icon" || token == "apple-touch-icon-precomposed" {
				isApple = true
			}
		}
		if !isIcon && !isApple {
			continue
		}
		candidate := href
		if !strings.HasPrefix(strings.ToLower(href), "data:") {
			resolved := resolveUpstreamLogoFetchURL(pageURL, href)
			if resolved == "" {
				continue
			}
			candidate = resolved
		}
		lowerHref := strings.ToLower(href)
		switch {
		case isIcon && (strings.Contains(typ, "svg") || strings.Contains(typ, "png") || strings.Contains(typ, "webp") || strings.HasSuffix(lowerHref, ".svg") || strings.HasSuffix(lowerHref, ".png") || strings.HasSuffix(lowerHref, ".webp")):
			tier1 = append(tier1, candidate)
		case isApple:
			tier2 = append(tier2, candidate)
		default:
			tier3 = append(tier3, candidate)
		}
	}
	merged := make([]string, 0, len(tier1)+len(tier2)+len(tier3))
	seen := map[string]struct{}{}
	for _, group := range [][]string{tier1, tier2, tier3} {
		for _, item := range group {
			if _, dup := seen[item]; dup {
				continue
			}
			seen[item] = struct{}{}
			merged = append(merged, item)
			if len(merged) >= 4 {
				return merged
			}
		}
	}
	return merged
}

func (a *upstreamAdapter) defaultLogoPaths() []string {
	if a.platform == "sub2api" {
		return []string{"/logo.svg", "/logo.png", "/favicon.ico", "/favicon.svg", "/favicon.png"}
	}
	return []string{"/logo.png", "/favicon.ico", "/favicon.svg", "/logo.svg", "/favicon.png"}
}

// resolveSiteLogo resolves the upstream site's icon into a compact, validated
// data URI so browsers never issue cross-origin or tracking requests and work
// reliably across NewAPI/Sub2API defaults, large uploaded logos, and external
// CDN-hosted logos. Best-effort: failures return a sanitized same-origin URL or "".
func (a *upstreamAdapter) resolveSiteLogo(ctx context.Context, rawLogo string) string {
	trimmed := strings.TrimSpace(rawLogo)
	if trimmed != "" {
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "data:") || strings.HasPrefix(trimmed, "<svg") || strings.HasPrefix(trimmed, "<?xml") {
			if normalized := normalizeUpstreamLogoDataURI(trimmed); normalized != "" {
				return normalized
			}
		}
	}
	fallbackSameOrigin := sanitizeUpstreamSiteLogo(a.baseURL, trimmed)
	logoCtx, cancel := context.WithTimeout(ctx, upstreamLogoBudget)
	defer cancel()
	client := a.logoHTTPClient()
	seen := map[string]struct{}{}

	tryCandidate := func(candidate string) string {
		if logoCtx.Err() != nil {
			return ""
		}
		c := strings.TrimSpace(candidate)
		if c == "" {
			return ""
		}
		lower := strings.ToLower(c)
		if strings.HasPrefix(lower, "data:") || strings.HasPrefix(c, "<svg") || strings.HasPrefix(c, "<?xml") {
			return normalizeUpstreamLogoDataURI(c)
		}
		resolved := resolveUpstreamLogoFetchURL(a.baseURL, c)
		if resolved == "" {
			return ""
		}
		if _, dup := seen[resolved]; dup {
			return ""
		}
		seen[resolved] = struct{}{}
		body, contentType, _, ok := a.fetchLogoResource(logoCtx, client, resolved, "image/webp,image/png,image/svg+xml,image/*;q=0.9,*/*;q=0.5", maxUpstreamLogoFetchBytes)
		if !ok {
			return ""
		}
		return normalizeUpstreamLogoBytes(contentType, body)
	}

	if trimmed != "" {
		if got := tryCandidate(trimmed); got != "" {
			return got
		}
	}

	if logoCtx.Err() == nil {
		pages := []string{a.baseURL + "/"}
		if a.origin != "" && a.origin != a.baseURL {
			pages = append(pages, a.origin+"/")
		}
		for _, page := range pages {
			if logoCtx.Err() != nil {
				break
			}
			if htmlBody, contentType, finalURL, ok := a.fetchLogoResource(logoCtx, client, page, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5", maxUpstreamLogoHTMLBytes); ok {
				ct := strings.ToLower(contentType)
				head := bytes.ToLower(htmlBody[:min(len(htmlBody), 256)])
				if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") || bytes.Contains(head, []byte("<html")) || bytes.Contains(head, []byte("<!doctype html")) {
					for _, cand := range extractHTMLIconCandidates(finalURL, htmlBody) {
						if got := tryCandidate(cand); got != "" {
							return got
						}
					}
				}
			}
		}
	}

	prefixes := []string{a.baseURL}
	if a.origin != "" && a.origin != a.baseURL {
		prefixes = append(prefixes, a.origin)
	}
	for _, prefix := range prefixes {
		for _, path := range a.defaultLogoPaths() {
			if logoCtx.Err() != nil {
				break
			}
			if got := tryCandidate(prefix + path); got != "" {
				return got
			}
		}
	}

	return fallbackSameOrigin
}
