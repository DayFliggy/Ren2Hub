package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEarlyNativeAuthError(t *testing.T) {
	source := `export const meta = {apiVersion: 1, key: "early-error-test-%s", name: "Early", version: "1.0.0", author: {name: "Test"}, models: ["early"], fetchMode: "per_task", earlyNativeError: true, routes: [%s]};
export function buildSubmitRequest() { return {url: "https://example.com"}; }
export function parseSubmitResponse() { return {taskId: "one"}; }
export function buildQueryRequest() { return {url: "https://example.com"}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
export const native = {decode() { return {kind: "submit", model: "early", requestBody: {}}; }, render(_ctx, task) { return task; }, error(ctx, error) { return {vendor: true, method: ctx.method, path: ctx.path, bodyIsNull: ctx.body === null, paramsEmpty: Object.keys(ctx.params).length === 0, queryEmpty: Object.keys(ctx.query).length === 0, headersEmpty: Object.keys(ctx.requestHeaders).length === 0, code: error.code, status: error.httpStatus}; }};`

	for _, route := range []struct {
		name        string
		method      string
		path        string
		declaration string
	}{
		{name: "submit", method: http.MethodPost, path: "/early/submit", declaration: `{method: "POST", path: "/early/submit", type: "submit", decode: "decode", render: "render"}`},
		{name: "query", method: http.MethodGet, path: "/early/query/task-1", declaration: `{method: "GET", path: "/early/query/:task_id", type: "query", render: "render"}`},
		{name: "dynamic", method: http.MethodPost, path: "/early/dynamic", declaration: `{method: "POST", path: "/early/dynamic", type: "dynamic", decode: "decode", render: "render"}`},
	} {
		plugin, err := jsplugin.CompilePlugin(fmt.Sprintf(source, route.name, route.declaration), jsplugin.Options{})
		require.NoError(t, err)
		for _, tc := range []struct {
			name   string
			status int
			code   string
		}{
			{name: "unauthorized", status: http.StatusUnauthorized, code: "authentication_error"},
			{name: "forbidden", status: http.StatusForbidden, code: "permission_denied"},
		} {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(route.method, route.path+"?secret=query", strings.NewReader(`{"secret":true}`))
				c.Request.Header.Set("Authorization", "Bearer sk-secret")
				c.Set(common.RequestIdKey, "early-test")
				binding := jsplugin.RouteBinding{Plugin: plugin, Route: plugin.Meta.Routes[0]}
				c.Set(jsplugin.ContextKeyPinnedRoute, jsplugin.PinnedRoute{Plugin: plugin, Route: plugin.Meta.Routes[0], Candidates: []jsplugin.RouteBinding{binding}})

				abortTokenAuthMessage(c, tc.status, "internal authentication detail")

				assert.True(t, c.IsAborted())
				assert.Equal(t, tc.status, recorder.Code)
				assert.JSONEq(t, fmt.Sprintf(`{"vendor":true,"method":%q,"path":%q,"bodyIsNull":true,"paramsEmpty":true,"queryEmpty":true,"headersEmpty":true,"code":%q,"status":%d}`, route.method, route.path, tc.code, tc.status), recorder.Body.String())
				assert.NotContains(t, recorder.Body.String(), "internal authentication detail")
				assert.NotContains(t, recorder.Body.String(), "secret")
			})
		}
	}
}

func TestEarlyNativeAuthErrorFallsBackOutsideSafeObjectResponses(t *testing.T) {
	tests := []struct {
		name       string
		routes     string
		hook       string
		candidates int
		prepared   bool
		status     int
	}{
		{name: "legacy default", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {vendor:true};}`, status: http.StatusUnauthorized},
		{name: "non task route", routes: `{method:"GET",path:"/early",type:"read",source:"models",render:"render"}`, hook: `error(){return {vendor:true};}`, status: http.StatusUnauthorized},
		{name: "shared candidates", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {vendor:true};}`, candidates: 2, status: http.StatusUnauthorized},
		{name: "already prepared", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {vendor:true};}`, prepared: true, status: http.StatusUnauthorized},
		{name: "429 is never customized", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {vendor:true};}`, status: http.StatusTooManyRequests},
		{name: "reply wrapper rejected", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {__status:200,ok:true};}`, status: http.StatusUnauthorized},
		{name: "empty body rejected", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {};}`, status: http.StatusForbidden},
		{name: "scalar body rejected", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return "oops";}`, status: http.StatusForbidden},
		{name: "oversized body rejected", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){return {message:"x".repeat(70000)};}`, status: http.StatusUnauthorized},
		{name: "throwing hook", routes: `{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}`, hook: `error(){throw new Error("private hook detail");}`, status: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			optIn := "earlyNativeError: true,"
			if tc.name == "legacy default" {
				optIn = ""
			}
			source := fmt.Sprintf(`export const meta={apiVersion:1,key:"earlyfb-%d",name:"Early",version:"1.0.0",author:{name:"Test"},models:["early"],fetchMode:"per_task",%s routes:[%s]}; export function buildSubmitRequest(){return {}} export function parseSubmitResponse(){return {taskId:"one"}} export function buildQueryRequest(){return {}} export function parseTaskResult(){return {status:"SUCCESS"}} export const native={decode(){return {kind:"submit",model:"early"}},render(_ctx,task){return task},%s};`, len(tc.name), optIn, tc.routes, tc.hook)
			plugin, err := jsplugin.CompilePlugin(source, jsplugin.Options{})
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/early", nil)
			c.Set(common.RequestIdKey, "fallback-request")
			binding := jsplugin.RouteBinding{Plugin: plugin, Route: plugin.Meta.Routes[0]}
			candidates := []jsplugin.RouteBinding{binding}
			if tc.candidates == 2 {
				other, compileErr := jsplugin.CompilePlugin(strings.Replace(source, "earlyfb-", "other-", 1), jsplugin.Options{})
				require.NoError(t, compileErr)
				candidates = append(candidates, jsplugin.RouteBinding{Plugin: other, Route: other.Meta.Routes[0]})
			}
			c.Set(jsplugin.ContextKeyPinnedRoute, jsplugin.PinnedRoute{Plugin: plugin, Route: plugin.Meta.Routes[0], Candidates: candidates})
			if tc.prepared {
				c.Set(jsplugin.ContextKeyRouteRequest, jsplugin.RouteRequestContext{Path: "/early", Method: http.MethodPost})
			}

			abortTokenAuthMessage(c, tc.status, "internal detail")

			assert.Equal(t, tc.status, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"type":"new_api_error"`)
			assert.NotContains(t, recorder.Body.String(), `"vendor"`)
			assert.Contains(t, recorder.Body.String(), "internal detail", "fallback preserves the host error message")
			assert.NotContains(t, recorder.Body.String(), "private hook detail")
		})
	}
}

func TestEarlyNativeAuthErrorDeadlineAndRecovery(t *testing.T) {
	for _, busySlot := range []bool{false, true} {
		t.Run(fmt.Sprintf("occupied_slot=%t", busySlot), func(t *testing.T) {
			entered := make(chan struct{}, 1)
			release := make(chan struct{})
			releaseBusy := sync.OnceFunc(func() { close(release) })
			t.Cleanup(releaseBusy)
			plugin, err := jsplugin.CompilePlugin(`export const meta={apiVersion:1,key:"early-deadline",name:"Early",version:"1.0.0",author:{name:"Test"},models:["early"],fetchMode:"per_task",earlyNativeError:true,routes:[{method:"POST",path:"/early",type:"submit",decode:"decode",render:"render"}]};
export function buildSubmitRequest(){return {}} export function parseSubmitResponse(){return {taskId:"one"}} export function buildQueryRequest(){return {}} export function parseTaskResult(){return {status:"SUCCESS"}}
export function busy(){return utils.unixNow()}
export const native={decode(){return {kind:"submit",model:"early"}},render(_ctx,task){return task},error(_ctx,error){if(error.requestId==="timeout-request"){while(true){}} return {vendor:true}}};`, jsplugin.Options{
				Concurrency: 1,
				Timeout:     2 * time.Second,
				Now: func() time.Time {
					entered <- struct{}{}
					<-release
					return time.Unix(1, 0)
				},
			})
			require.NoError(t, err)
			var busyDone chan error
			if busySlot {
				busyDone = make(chan error, 1)
				go func() {
					_, callErr := plugin.Engine.Call(t.Context(), "busy")
					busyDone <- callErr
				}()
				select {
				case <-entered:
				case <-time.After(2 * time.Second):
					t.Fatal("blocking hook did not enter")
				}
			}
			invoke := func(requestID string) *httptest.ResponseRecorder {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/early", nil)
				c.Set(common.RequestIdKey, requestID)
				binding := jsplugin.RouteBinding{Plugin: plugin, Route: plugin.Meta.Routes[0]}
				c.Set(jsplugin.ContextKeyPinnedRoute, jsplugin.PinnedRoute{Plugin: plugin, Route: binding.Route, Candidates: []jsplugin.RouteBinding{binding}})
				abortTokenAuthMessage(c, http.StatusUnauthorized, "host authentication error")
				assert.True(t, c.IsAborted())
				return recorder
			}
			started := time.Now()
			recorder := invoke("timeout-request")
			assert.Less(t, time.Since(started), earlyNativeErrorTimeout+time.Second, "deadline covers admission and execution")
			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
			assert.Contains(t, recorder.Body.String(), `"type":"new_api_error"`)
			if busySlot {
				releaseBusy()
				select {
				case callErr := <-busyDone:
					require.NoError(t, callErr)
				case <-time.After(2 * time.Second):
					t.Fatal("blocking hook did not finish")
				}
			}
			recovered := invoke("recovered-request")
			assert.Equal(t, http.StatusUnauthorized, recovered.Code)
			assert.JSONEq(t, `{"vendor":true}`, recovered.Body.String(), "timed-out calls release the runtime slot")
		})
	}
}
