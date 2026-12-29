package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func createTestManagedAccount(t *testing.T, platform, baseURL string, cred UpstreamCredential, groupsJSON, siteMetaJSON string) model.UpstreamAccount {
	t.Helper()
	t.Setenv("CRYPTO_SECRET", "test-upstream-models-secret")
	account := model.UpstreamAccount{
		CredentialUID: "models-test-" + platform + "-" + t.Name(),
		Platform:      platform,
		Name:          "test-" + platform,
		BaseURL:       baseURL,
		Status:        "active",
		GroupsJSON:    groupsJSON,
		SiteMetaJSON:  siteMetaJSON,
	}
	cipher, err := sealUpstreamCredential(&account, cred)
	require.NoError(t, err)
	account.CredentialCiphertext = cipher
	require.NoError(t, model.CreateUpstreamAccount(&account))
	return account
}

func TestFetchManagedUpstreamModelsNewAPI(t *testing.T) {
	setupUpstreamRatioTest(t)
	var lastAuth string
	var lastModelsQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token/17":
			fmt.Fprint(w, `{"success":true,"data":{"id":17,"name":"demo","status":1,"expired_time":-1,"unlimited_quota":true,"remain_quota":0,"group":"vip"}}`)
		case "/api/token/17/key":
			fmt.Fprint(w, `{"success":true,"data":{"key":"abc123"}}`)
		case "/v1/models":
			lastAuth = r.Header.Get("Authorization")
			fmt.Fprint(w, `{"data":[{"id":"gpt-5"},{"id":" gpt-5 "},{"id":"claude-4"},{"id":""}]}`)
		case "/api/user/models":
			lastModelsQuery = r.URL.Query().Get("group")
			if lastModelsQuery == "wrapped" {
				fmt.Fprint(w, `{"success":true,"data":{"models":["o4-mini","o4-mini","gpt-5"]}}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":["gpt-4o","deepseek-r1","gpt-4o"]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	account := createTestManagedAccount(t, "newapi", srv.URL, UpstreamCredential{PAT: "test-pat"}, `[]`, `{"upstream_group":"default"}`)

	// 1. Active key fetches directly via /v1/models with sk- prefix and source=key.
	res, err := FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 17})
	require.NoError(t, err)
	require.Equal(t, "Bearer sk-abc123", lastAuth)
	require.Equal(t, UpstreamModelSourceKey, res.Source)
	require.False(t, res.Truncated)
	require.Equal(t, []string{"gpt-5", "claude-4"}, res.Models)

	// 2. Keyless mode uses explicit group or cached user group and reports source=group_catalog.
	res, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{Group: "wrapped"})
	require.NoError(t, err)
	require.Equal(t, UpstreamModelSourceGroupCatalog, res.Source)
	require.False(t, res.Truncated)
	require.Equal(t, []string{"o4-mini", "gpt-5"}, res.Models)

	res, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{})
	require.NoError(t, err)
	require.Equal(t, "default", lastModelsQuery)
	require.Equal(t, UpstreamModelSourceGroupCatalog, res.Source)
	require.Equal(t, []string{"gpt-4o", "deepseek-r1"}, res.Models)

	// 3. Rejects cross-origin base_url.
	_, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{BaseURL: "https://other.invalid"})
	require.EqualError(t, err, "invalid_base_url")
}

func TestFetchManagedUpstreamModelsKeyFailureDoesNotFallback(t *testing.T) {
	setupUpstreamRatioTest(t)
	v1Status := http.StatusServiceUnavailable
	keyStatus := 1
	catalogHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token/17":
			fmt.Fprintf(w, `{"success":true,"data":{"id":17,"name":"demo","status":%d,"expired_time":-1,"unlimited_quota":true,"remain_quota":0,"group":"vip"}}`, keyStatus)
		case "/api/token/17/key":
			fmt.Fprint(w, `{"success":true,"data":{"key":"abc123"}}`)
		case "/v1/models":
			w.WriteHeader(v1Status)
		case "/api/user/models":
			catalogHits++
			fmt.Fprint(w, `{"success":true,"data":["restricted-model","allowed-model"]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	account := createTestManagedAccount(t, "newapi", srv.URL, UpstreamCredential{PAT: "test-pat"}, `[]`, `{"upstream_group":"default"}`)

	// 503 on /v1/models must fail directly and never fall back to /api/user/models.
	_, err := FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 17})
	require.EqualError(t, err, "upstream_http_503")
	require.Zero(t, catalogHits)

	// 403 on /v1/models must fail with upstream_auth_failed and never fall back.
	v1Status = http.StatusForbidden
	_, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 17})
	require.EqualError(t, err, "upstream_auth_failed")
	require.Zero(t, catalogHits)

	// Inactive key must fail with upstream_key_inactive instead of returning group catalog models.
	keyStatus = 2
	_, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 17})
	require.EqualError(t, err, "upstream_key_inactive")
	require.Zero(t, catalogHits)
}

func TestFetchManagedUpstreamModelsSub2API(t *testing.T) {
	setupUpstreamRatioTest(t)
	var lastPath string
	var lastAuth string
	emptyAvailable := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/keys/21":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"code":0,"data":{"id":21,"name":"anti","key":"raw-sub2-key","status":"active","group_id":11,"group":{"id":11,"name":"AntiGroup","platform":"antigravity"}}}`)
				return
			}
		case "/antigravity/v1/models", "/custom/v1/models":
			lastPath = r.URL.Path
			lastAuth = r.Header.Get("Authorization")
			fmt.Fprint(w, `{"data":[{"id":"gemini-2.5-pro"},{"id":"claude-sonnet-4"}]}`)
		case "/api/v1/channels/available":
			if emptyAvailable {
				fmt.Fprint(w, `{"code":0,"data":[]}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":[{"platforms":[{"groups":[{"id":10,"name":"OpenAI"}],"supported_models":[{"name":"gpt-5"}]},{"groups":[{"id":11,"name":"AntiGroup"}],"supported_models":[{"name":"gemini-2.5-flash"},{"name":"gemini-2.5-pro"}]}]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	groupsJSON := `[{"id":10,"name":"OpenAI","platform":"openai","ratio":"1"},{"id":11,"name":"AntiGroup","platform":"antigravity","ratio":"2"}]`
	account := createTestManagedAccount(t, "sub2api", srv.URL, UpstreamCredential{AccessToken: "sub-token", AccessExpiresAt: time.Now().Add(4 * time.Hour).Unix(), RefreshExpiresAt: time.Now().Add(14 * 24 * time.Hour).Unix()}, groupsJSON, `{}`)

	// 1. Active key resolves antigravity default path and calls /antigravity/v1/models.
	res, err := FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 21})
	require.NoError(t, err)
	require.Equal(t, "/antigravity/v1/models", lastPath)
	require.Equal(t, "Bearer raw-sub2-key", lastAuth)
	require.Equal(t, UpstreamModelSourceKey, res.Source)
	require.Equal(t, []string{"gemini-2.5-pro", "claude-sonnet-4"}, res.Models)

	// 2. Custom same-origin base_url overrides default path.
	res, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 21, BaseURL: strings.TrimRight(srv.URL, "/") + "/custom"})
	require.NoError(t, err)
	require.Equal(t, "/custom/v1/models", lastPath)
	require.Equal(t, UpstreamModelSourceKey, res.Source)
	require.Equal(t, []string{"gemini-2.5-pro", "claude-sonnet-4"}, res.Models)

	// 3. Keyless mode filters /api/v1/channels/available by group_id and marks group_catalog.
	res, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{GroupID: 10})
	require.NoError(t, err)
	require.Equal(t, UpstreamModelSourceGroupCatalog, res.Source)
	require.Equal(t, []string{"gpt-5"}, res.Models)

	// 4. Keyless mode returns upstream_models_key_required when site returns empty list.
	emptyAvailable = true
	_, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{GroupID: 10})
	require.EqualError(t, err, "upstream_models_key_required")
}

func TestFetchManagedUpstreamModelsSub2APIServerErrorNotKeyRequired(t *testing.T) {
	setupUpstreamRatioTest(t)
	availableStatus := http.StatusServiceUnavailable
	v1Status := http.StatusServiceUnavailable
	availableHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/keys/21":
			fmt.Fprint(w, `{"code":0,"data":{"id":21,"name":"anti","key":"raw-sub2-key","status":"active","group_id":11,"group":{"id":11,"name":"AntiGroup","platform":"antigravity"}}}`)
		case "/antigravity/v1/models":
			w.WriteHeader(v1Status)
		case "/api/v1/channels/available":
			availableHits++
			w.WriteHeader(availableStatus)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	groupsJSON := `[{"id":11,"name":"AntiGroup","platform":"antigravity","ratio":"2"}]`
	account := createTestManagedAccount(t, "sub2api", srv.URL, UpstreamCredential{AccessToken: "sub-token", AccessExpiresAt: time.Now().Add(4 * time.Hour).Unix(), RefreshExpiresAt: time.Now().Add(14 * 24 * time.Hour).Unix()}, groupsJSON, `{}`)

	// Key-scoped /v1/models failure must not fall back to /api/v1/channels/available.
	_, err := FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 21})
	require.EqualError(t, err, "upstream_http_503")
	require.Zero(t, availableHits)

	// Keyless 503 must propagate upstream_http_503 instead of upstream_models_key_required.
	_, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{GroupID: 11})
	require.EqualError(t, err, "upstream_http_503")
	require.Equal(t, 1, availableHits)

	// Keyless 404 (unsupported endpoint) maps to upstream_models_key_required.
	availableStatus = http.StatusNotFound
	_, err = FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{GroupID: 11})
	require.EqualError(t, err, "upstream_models_key_required")
}

func TestFetchManagedUpstreamModelsSub2APISnapshotFailurePropagates(t *testing.T) {
	setupUpstreamRatioTest(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/keys/21":
			fmt.Fprint(w, `{"code":0,"data":{"id":21,"name":"anti","key":"raw-sub2-key","status":"active","group_id":99}}`)
		case "/api/v1/auth/me":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	// Cached groups do not contain group 99, forcing Snapshot refresh which returns 503.
	account := createTestManagedAccount(t, "sub2api", srv.URL, UpstreamCredential{
		AccessToken:      "sub-token",
		AccessExpiresAt:  time.Now().Add(4 * time.Hour).Unix(),
		RefreshExpiresAt: time.Now().Add(14 * 24 * time.Hour).Unix(),
	}, `[]`, `{}`)

	_, err := FetchManagedUpstreamModels(context.Background(), account.ID, UpstreamModelFetchInput{KeyID: 21})
	require.EqualError(t, err, "upstream_http_503")
}

func TestNormalizeUpstreamModelIDsFiltersCSVAndControlChars(t *testing.T) {
	got, truncated := normalizeUpstreamModelIDs([]string{
		"gpt-5",
		"bad,comma",
		"bad\nnewline",
		"bad\x00nul",
		strings.Repeat("x", 256),
		"claude-4",
	})
	require.False(t, truncated)
	require.Equal(t, []string{"gpt-5", "claude-4"}, got)

	_, err := normalizeAndValidateChannelModels("gpt-5,bad\nmodel")
	require.EqualError(t, err, "invalid_upstream_request")
}

func TestCreateManagedChannelRejectsMultilineRemoteKey(t *testing.T) {
	setupUpstreamRatioTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Ability{}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			fmt.Fprint(w, `{"success":true,"data":{"system_name":"Demo"}}`)
		case "/api/user/self":
			fmt.Fprint(w, `{"success":true,"data":{"id":1,"username":"demo","group":"default","quota":1000}}`)
		case "/api/user/self/groups":
			fmt.Fprint(w, `{"success":true,"data":{"default":{"ratio":1}}}`)
		case "/api/token/17":
			fmt.Fprint(w, `{"success":true,"data":{"id":17,"name":"demo","status":1,"expired_time":-1,"unlimited_quota":true,"remain_quota":0,"group":"default"}}`)
		case "/api/token/17/key":
			fmt.Fprint(w, `{"success":true,"data":{"key":"line1\nline2"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	account := createTestManagedAccount(t, "newapi", srv.URL, UpstreamCredential{PAT: "test-pat"}, `[]`, `{"upstream_group":"default"}`)
	_, err := CreateManagedChannel(context.Background(), account.ID, 17, nil, "demo", "gpt-5", "")
	require.EqualError(t, err, "upstream_invalid_response")
}

func TestFetchManagedUpstreamModelsTruncatedFlag(t *testing.T) {
	exact := make([]string, maxUpstreamFetchedModels)
	for i := range exact {
		exact[i] = fmt.Sprintf("model-%d", i)
	}
	got, truncated := normalizeUpstreamModelIDs(exact)
	require.Len(t, got, maxUpstreamFetchedModels)
	require.False(t, truncated)

	// Duplicate of an existing model at limit is not truncation.
	withDup := append(append([]string{}, exact...), "model-0")
	got, truncated = normalizeUpstreamModelIDs(withDup)
	require.Len(t, got, maxUpstreamFetchedModels)
	require.False(t, truncated)

	// One extra distinct model triggers truncation.
	withExtra := append(append([]string{}, exact...), "model-overflow")
	got, truncated = normalizeUpstreamModelIDs(withExtra)
	require.Len(t, got, maxUpstreamFetchedModels)
	require.True(t, truncated)
}

func TestCreateManagedChannelRejectsOverlongModel(t *testing.T) {
	overlong := strings.Repeat("a", 256)
	_, err := CreateManagedChannel(context.Background(), 1, 1, nil, "demo", overlong, "")
	require.EqualError(t, err, "invalid_channel_model_too_long")

	exact255 := strings.Repeat("b", 255)
	normalized, err := normalizeAndValidateChannelModels(" " + exact255 + " , " + exact255 + " ")
	require.NoError(t, err)
	require.Equal(t, exact255, normalized)
}

func TestCreateManagedChannelWithAdvancedOptions(t *testing.T) {
	setupUpstreamRatioTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Ability{}))
	remoteHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteHits++
		switch r.URL.Path {
		case "/api/status":
			fmt.Fprint(w, `{"success":true,"data":{"system_name":"Demo"}}`)
		case "/api/user/self":
			fmt.Fprint(w, `{"success":true,"data":{"id":1,"username":"demo","group":"default","quota":1000}}`)
		case "/api/user/self/groups":
			fmt.Fprint(w, `{"success":true,"data":{"default":{"ratio":1}}}`)
		case "/api/token/17":
			fmt.Fprint(w, `{"success":true,"data":{"id":17,"name":"demo","status":1,"expired_time":-1,"unlimited_quota":true,"remain_quota":0,"group":"default"}}`)
		case "/api/token/17/key":
			fmt.Fprint(w, `{"success":true,"data":{"key":"abc123"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	account := createTestManagedAccount(t, "newapi", srv.URL, UpstreamCredential{PAT: "test-pat"}, `[]`, `{"upstream_group":"default"}`)

	// Invalid model_mapping fails before touching upstream remote endpoints.
	_, err := CreateManagedChannelWithOptions(context.Background(), account.ID, 17, nil, "demo", "gpt-5", "", &UpstreamChannelCreateOptions{
		ModelMapping: `{bad`,
	})
	require.EqualError(t, err, "invalid_upstream_request")
	require.Zero(t, remoteHits)

	prio := int64(10)
	weight := uint(5)
	maxConc := 12
	autoBan := 0
	chID, err := CreateManagedChannelWithOptions(context.Background(), account.ID, 17, nil, "advanced-ch", "gpt-5, local-alias ", "", &UpstreamChannelCreateOptions{
		ModelMapping:                       `{"local-alias":"gpt-5"}`,
		Priority:                           &prio,
		Weight:                             &weight,
		MaxConcurrency:                     &maxConc,
		TestModel:                          "gpt-5",
		AutoBan:                            &autoBan,
		Tag:                                "prod",
		Remark:                             "managed advanced",
		HeaderOverride:                     `{"X-Trace":"1"}`,
		ParamOverride:                      `{"temperature":0.2}`,
		StatusCodeMapping:                  `{"400":"500"}`,
		SystemPrompt:                       "Be concise",
		SystemPromptOverride:               true,
		UpstreamModelUpdateCheckEnabled:    true,
		UpstreamModelUpdateAutoSyncEnabled: true,
	})
	require.NoError(t, err)
	require.Greater(t, chID, 0)

	saved, err := model.GetChannelById(chID, true)
	require.NoError(t, err)
	require.Equal(t, "gpt-5,local-alias", saved.Models)
	require.Equal(t, `{"local-alias":"gpt-5"}`, saved.GetModelMapping())
	require.Equal(t, int64(10), saved.GetPriority())
	require.Equal(t, 5, saved.GetWeight())
	require.Equal(t, 12, saved.MaxConcurrency)
	require.NotNil(t, saved.TestModel)
	require.Equal(t, "gpt-5", *saved.TestModel)
	require.False(t, saved.GetAutoBan())
	require.Equal(t, "prod", saved.GetTag())
	require.NotNil(t, saved.Remark)
	require.Equal(t, "managed advanced", *saved.Remark)
	require.Equal(t, map[string]any{"X-Trace": "1"}, saved.GetHeaderOverride())
	require.Equal(t, map[string]any{"temperature": 0.2}, saved.GetParamOverride())
	require.Equal(t, `{"400":"500"}`, saved.GetStatusCodeMapping())
	require.Equal(t, "Be concise", saved.GetSetting().SystemPrompt)
	require.True(t, saved.GetSetting().SystemPromptOverride)
	require.True(t, saved.GetOtherSettings().UpstreamModelUpdateCheckEnabled)
	require.True(t, saved.GetOtherSettings().UpstreamModelUpdateAutoSyncEnabled)
}
