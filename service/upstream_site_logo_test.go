package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func makeTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			// Non-uniform pattern so large images exceed the old 16KB base64 limit.
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*7 + y*13) & 0xff),
				G: uint8((x*17 ^ y*29) & 0xff),
				B: uint8((x*31 + y*3) & 0xff),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func makeTestICO(t *testing.T, pngFrames [][]byte, dims []int) []byte {
	t.Helper()
	require.Equal(t, len(pngFrames), len(dims))
	var out bytes.Buffer
	// ICONDIR header: reserved=0, type=1, count=len
	require.NoError(t, binary.Write(&out, binary.LittleEndian, uint16(0)))
	require.NoError(t, binary.Write(&out, binary.LittleEndian, uint16(1)))
	require.NoError(t, binary.Write(&out, binary.LittleEndian, uint16(len(pngFrames))))
	offset := uint32(6 + len(pngFrames)*16)
	for i, frame := range pngFrames {
		d := dims[i]
		b := byte(d)
		if d >= 256 {
			b = 0
		}
		out.Write([]byte{b, b, 0, 0})
		require.NoError(t, binary.Write(&out, binary.LittleEndian, uint16(1)))
		require.NoError(t, binary.Write(&out, binary.LittleEndian, uint16(32)))
		require.NoError(t, binary.Write(&out, binary.LittleEndian, uint32(len(frame))))
		require.NoError(t, binary.Write(&out, binary.LittleEndian, offset))
		offset += uint32(len(frame))
	}
	for _, frame := range pngFrames {
		out.Write(frame)
	}
	return out.Bytes()
}

func TestResolveUpstreamSiteLogoFallbackAndNormalization(t *testing.T) {
	const safeSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="16" fill="#0A1A39"/><circle cx="32" cy="32" r="16" fill="#39D9E7"/></svg>`
	smallPNG := makeTestPNG(t, 48, 48)
	largePNG := makeTestPNG(t, 320, 320)
	largePNGDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(largePNG)
	require.Greater(t, len(largePNGDataURI), upstreamLogoSmallDataLen, "test fixture should exceed old 16KB cap")

	t.Run("Sub2API downscales large uploaded base64 logo", func(t *testing.T) {
		a := mockUpstream(t, "sub2api", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/settings/public":
				fmt.Fprintf(w, `{"code":0,"data":{"site_name":"Big Logo Sub","site_logo":%q,"version":"0.2.30","turnstile_enabled":false}}`, largePNGDataURI)
			case "/api/v1/auth/me":
				fmt.Fprint(w, `{"code":0,"data":{"username":"ops","balance":"10"}}`)
			case "/api/v1/groups/available", "/api/v1/subscriptions/progress":
				fmt.Fprint(w, `{"code":0,"data":[]}`)
			case "/api/v1/groups/rates":
				fmt.Fprint(w, `{"code":0,"data":{}}`)
			default:
				http.NotFound(w, r)
			}
		})
		snap, err := a.Snapshot(context.Background())
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(snap.SiteLogo, "data:image/png;base64,"))
		require.LessOrEqual(t, len(snap.SiteLogo), maxUpstreamLogoStoredDataLen)
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(snap.SiteLogo, "data:image/png;base64,"))
		require.NoError(t, err)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Equal(t, upstreamLogoTargetDim, cfg.Width)
		require.Equal(t, upstreamLogoTargetDim, cfg.Height)
	})

	t.Run("Sub2API discovers default logo.svg via HTML and fallback when site_logo is empty", func(t *testing.T) {
		a := mockUpstream(t, "sub2api", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/settings/public":
				fmt.Fprint(w, `{"code":0,"data":{"site_name":"Sub Default","site_logo":"","version":"0.2.30","turnstile_enabled":false}}`)
			case "/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<!doctype html><html><head><link rel="icon" type="image/svg+xml" href="/logo.svg" /></head><body></body></html>`)
			case "/logo.svg":
				w.Header().Set("Content-Type", "image/svg+xml")
				fmt.Fprint(w, safeSVG)
			default:
				http.NotFound(w, r)
			}
		})
		caps, err := a.Probe(context.Background())
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(caps.SiteLogo, "data:image/svg+xml;base64,"))
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(caps.SiteLogo, "data:image/svg+xml;base64,"))
		require.NoError(t, err)
		require.Equal(t, safeSVG, string(decoded))
	})

	t.Run("NewAPI falls back to /logo.png when status.logo is empty", func(t *testing.T) {
		a := mockUpstream(t, "newapi", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/status":
				fmt.Fprint(w, `{"success":true,"data":{"system_name":"TokenGo","logo":"","version":"1.0.0-rc.53","turnstile_check":false,"password_login_enabled":true}}`)
			case "/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<!doctype html><html><head><title>TokenGo</title></head><body></body></html>`)
			case "/logo.png":
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(smallPNG)
			default:
				http.NotFound(w, r)
			}
		})
		caps, err := a.Probe(context.Background())
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(caps.SiteLogo, "data:image/png;base64,"))
	})

	t.Run("NewAPI ignores SPA HTML on /logo.png and extracts best PNG frame from /favicon.ico", func(t *testing.T) {
		ico := makeTestICO(t, [][]byte{makeTestPNG(t, 16, 16), makeTestPNG(t, 64, 64)}, []int{16, 64})
		a := mockUpstream(t, "newapi", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/status":
				fmt.Fprint(w, `{"success":true,"data":{"system_name":"NewAPI SPA","logo":"","version":"1.0.0-rc.53","turnstile_check":false,"password_login_enabled":true}}`)
			case "/", "/logo.png":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<!doctype html><html><head><link rel="icon" href="/favicon.ico"></head><body>SPA</body></html>`)
			case "/favicon.ico":
				w.Header().Set("Content-Type", "image/x-icon")
				_, _ = w.Write(ico)
			default:
				http.NotFound(w, r)
			}
		})
		caps, err := a.Probe(context.Background())
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(caps.SiteLogo, "data:image/png;base64,"))
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(caps.SiteLogo, "data:image/png;base64,"))
		require.NoError(t, err)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		require.NoError(t, err)
		require.Equal(t, 64, cfg.Width)
		require.Equal(t, 64, cfg.Height)
	})

	t.Run("NewAPI proxies cross-origin CDN logo and rejects malicious SVG or private cross-origin targets", func(t *testing.T) {
		var cdnHits int
		cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cdnHits++
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(smallPNG)
		}))
		t.Cleanup(cdn.Close)

		// Cross-origin pointing to loopback / non-standard port is rejected without fetching.
		blocked := mockUpstream(t, "newapi", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/status":
				fmt.Fprintf(w, `{"success":true,"data":{"system_name":"Blocked","logo":%q,"version":"1.0.0-rc.53","turnstile_check":false,"password_login_enabled":true}}`, cdn.URL+"/brand.png")
			default:
				http.NotFound(w, r)
			}
		})
		caps, err := blocked.Probe(context.Background())
		require.NoError(t, err)
		require.Empty(t, caps.SiteLogo)
		require.Zero(t, cdnHits)

		// Malicious remote SVG is rejected.
		hostile := mockUpstream(t, "sub2api", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/settings/public":
				fmt.Fprint(w, `{"code":0,"data":{"site_name":"Evil","site_logo":"/evil.svg","version":"0.2.30","turnstile_enabled":false}}`)
			case "/evil.svg":
				w.Header().Set("Content-Type", "image/svg+xml")
				fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
			default:
				http.NotFound(w, r)
			}
		})
		caps, err = hostile.Probe(context.Background())
		require.NoError(t, err)
		require.Empty(t, caps.SiteLogo)
	})

	t.Run("Cross-origin public HTTPS CDN logo passes URL resolution and is normalized", func(t *testing.T) {
		require.Equal(t, "https://cdn.brand.example/logo.png", resolveUpstreamLogoFetchURL("https://api.vendor.example", "https://cdn.brand.example/logo.png"))
		require.Empty(t, resolveUpstreamLogoFetchURL("https://api.vendor.example", "https://cdn.brand.example:8443/logo.png"))
		require.Empty(t, resolveUpstreamLogoFetchURL("https://api.vendor.example", "http://127.0.0.1/logo.png"))
		require.Empty(t, resolveUpstreamLogoFetchURL("https://api.vendor.example", "http://169.254.169.254/latest/meta-data/"))
		// Same-origin non-standard test/custom port is still allowed because the upstream itself is on that origin.
		require.Equal(t, "http://127.0.0.1:18080/logo.png", resolveUpstreamLogoFetchURL("http://127.0.0.1:18080", "/logo.png"))
	})
}
