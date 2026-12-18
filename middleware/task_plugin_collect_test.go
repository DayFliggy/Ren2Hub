package middleware

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Shared collect routes must choose one decoder that can present every
// retrievable caller-owned task in the batch. Unknown, foreign, and discarded
// IDs are reported only after an owner is established.
func TestPrepareTaskPluginSharedDynamicQueryCollectsUnknownIDs(t *testing.T) {
	setupTaskPluginRouteDB(t)
	route := func(collect bool) string {
		missing := ""
		if collect {
			missing = `, missing: "collect"`
		}
		return `[{method: "POST", path: "/probe/v1/fetch", type: "dynamic", decode: "fetchJobs", render: "renderFetch"` + missing + `}]`
	}
	extra := func(key string) string {
		return fmt.Sprintf(`renderFetch(ctx, tasks) { return {by: %q, tasks: tasks.map(function(task) { return task.task_id; }), missed: ctx.missedTaskIds || null}; },`, key)
	}
	plugin := func(key string, collect bool) *jsplugin.LoadedPlugin {
		return compileTaskRoutePlugin(t, sharedRouteTestPluginSource(key, `["probe-model"]`, route(collect), extra(key)))
	}
	for _, task := range []*model.Task{
		{TaskID: "task_alpha", UserId: 7, Platform: constant.TaskPlatform("share-alpha"), Status: model.TaskStatusSuccess},
		{TaskID: "task_beta", UserId: 7, Platform: constant.TaskPlatform("share-beta"), Status: model.TaskStatusSuccess},
		{TaskID: "task_foreign", UserId: 8, Platform: constant.TaskPlatform("share-alpha"), Status: model.TaskStatusSuccess},
		{TaskID: "task_discarded", UserId: 7, Platform: constant.TaskPlatform("share-alpha"), Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{ResultDiscarded: true}},
	} {
		insertTaskPluginRouteTask(t, task)
	}
	alpha := plugin("share-alpha", true)
	both := sharedTaskPluginRouteRouter(t, alpha, plugin("share-beta", true))
	submit := compileTaskRoutePlugin(t, sharedRouteTestPluginSource("share-beta", `["probe-model"]`,
		`[{method:"POST",path:"/probe/v1/fetch",type:"submit",decode:"createJob",render:"jobStatus"}]`, ""))
	mixed := sharedTaskPluginRouteRouter(t, alpha, submit)
	other := compileTaskRoutePlugin(t, sharedRouteTestPluginSource("share-beta", `["probe-model"]`,
		strings.Replace(route(true), "fetchJobs", "fetchOther", 1), `fetchOther(ctx) { return {kind:"query",taskIds:ctx.body.value.other}; },`+extra("share-beta")))
	different := sharedTaskPluginRouteRouter(t, alpha, other)
	alphaOnly := sharedTaskPluginRouteRouter(t, plugin("share-alpha", true), plugin("share-beta", false))
	neither := sharedTaskPluginRouteRouter(t, plugin("share-alpha", false), plugin("share-beta", false))
	notFound := `{"code":"task_not_found","message":"Task not found","data":null}`

	for _, tc := range []struct {
		name, body, want string
		router           http.Handler
		status           int
	}{
		{name: "empty query never submits", router: mixed, status: http.StatusNotFound, body: `{"model":"probe-model","ids":[]}`, want: notFound},
		{name: "unowned query never submits", router: mixed, status: http.StatusNotFound, body: `{"model":"probe-model","ids":["task_beta"]}`, want: notFound},
		{name: "submit-only binding cannot own a query", router: mixed, status: http.StatusOK, body: `{"model":"probe-model","ids":["task_alpha","task_beta"]}`,
			want: `{"by":"share-alpha","tasks":["task_alpha"],"missed":["task_beta"]}`},
		{name: "different decoders disagree on owner", router: different, status: http.StatusNotFound, body: `{"ids":["task_alpha"],"other":["task_beta"]}`, want: notFound},
		{name: "rejected decoder cannot own a query", router: different, status: http.StatusOK, body: `{"ids":["task_alpha","task_beta"]}`,
			want: `{"by":"share-alpha","tasks":["task_alpha"],"missed":["task_beta"]}`},
		{name: "unknown id is missed once", router: both, status: http.StatusOK, body: `{"ids":["task_alpha","missing-task","missing-task"]}`,
			want: `{"by":"share-alpha","tasks":["task_alpha"],"missed":["missing-task"]}`},
		{name: "foreign and discarded ids are missed", router: both, status: http.StatusOK, body: `{"ids":["task_foreign","task_alpha","task_discarded"]}`,
			want: `{"by":"share-alpha","tasks":["task_alpha"],"missed":["task_foreign","task_discarded"]}`},
		{name: "later plugin owns known id", router: both, status: http.StatusOK, body: `{"ids":["missing-task","task_beta"]}`,
			want: `{"by":"share-beta","tasks":["task_beta"],"missed":["missing-task"]}`},
		{name: "split batch stays not found", router: both, status: http.StatusNotFound, body: `{"ids":["task_alpha","task_beta"]}`, want: notFound},
		{name: "nothing retrievable stays not found", router: both, status: http.StatusNotFound, body: `{"ids":["missing-a","missing-b"]}`, want: notFound},
		{name: "empty collect batch stays not found", router: both, status: http.StatusNotFound, body: `{"ids":[]}`, want: notFound},
		{name: "non-collect binding cannot take another task", router: alphaOnly, status: http.StatusNotFound, body: `{"ids":["task_alpha","task_beta"]}`, want: notFound},
		{name: "without collect a missing id stays not found", router: neither, status: http.StatusNotFound, body: `{"ids":["task_alpha","missing-task"]}`, want: notFound},
		{name: "legacy empty batch still renders", router: neither, status: http.StatusOK, body: `{"ids":[]}`,
			want: `{"by":"share-alpha","tasks":[],"missed":null}`},
		{name: "duplicate hits stay in order", router: both, status: http.StatusOK, body: `{"ids":["task_beta","task_beta"]}`,
			want: `{"by":"share-beta","tasks":["task_beta","task_beta"],"missed":[]}`},
		{name: "task ids remain case sensitive", router: both, status: http.StatusOK, body: `{"ids":["task_alpha","task_BETA"]}`,
			want: `{"by":"share-alpha","tasks":["task_alpha"],"missed":["task_BETA"]}`},
		{name: "legacy owner still answers", router: neither, status: http.StatusOK, body: `{"ids":["task_beta"]}`,
			want: `{"by":"share-beta","tasks":["task_beta"],"missed":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := performSharedRouteRequest(tc.router, http.MethodPost, "/probe/v1/fetch", tc.body)
			assert.Equal(t, tc.status, recorder.Code, recorder.Body.String())
			assert.JSONEq(t, tc.want, recorder.Body.String())
		})
	}
	owned := performSharedRouteRequest(both, http.MethodPost, "/share-alpha/probe/v1/fetch", `{"ids":["task_alpha","task_beta","missing-task"]}`)
	assert.Equal(t, http.StatusOK, owned.Code, owned.Body.String())
	assert.JSONEq(t, `{"by":"share-alpha","tasks":["task_alpha"],"missed":["task_beta","missing-task"]}`, owned.Body.String())
	empty := performSharedRouteRequest(both, http.MethodPost, "/share-alpha/probe/v1/fetch", `{"ids":[]}`)
	require.Equal(t, http.StatusOK, empty.Code)
	assert.JSONEq(t, `{"by":"share-alpha","tasks":[],"missed":[]}`, empty.Body.String())
}

func TestPrepareTaskPluginMultipartQueryUsesEligibleBinding(t *testing.T) {
	setupTaskPluginRouteDB(t)
	alpha := compileTaskRoutePlugin(t, sharedRouteTestPluginSource("share-alpha", `["probe-model"]`,
		`[{method:"POST",path:"/probe/v1/fetch",type:"dynamic",models:["probe-model"],decode:"fetchJobs",render:"jobStatus"}]`, ""))
	beta := compileTaskRoutePlugin(t, sharedRouteTestPluginSource("share-beta", `["probe-model"]`,
		`[{method:"POST",path:"/probe/v1/fetch",type:"dynamic",missing:"collect",decode:"decodeForm",render:"renderForm"}]`,
		`decodeForm(ctx) { return {kind:"query",taskIds:ctx.body.fields.ids}; }, renderForm(ctx,tasks) { return {by:meta.key,found:tasks.length,missed:ctx.missedTaskIds}; },`))
	insertTaskPluginRouteTask(t, &model.Task{TaskID: "task_beta", UserId: 7, Platform: "share-beta", Status: model.TaskStatusSuccess})
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("ids", "task_beta"))
	require.NoError(t, writer.WriteField("ids", "absent"))
	require.NoError(t, writer.Close())
	req := httptest.NewRequest(http.MethodPost, "/probe/v1/fetch", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	sharedTaskPluginRouteRouter(t, alpha, beta).ServeHTTP(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.JSONEq(t, `{"by":"share-beta","found":1,"missed":["absent"]}`, recorder.Body.String())
}
