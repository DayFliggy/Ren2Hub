package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProductionPluginCollectQueryUsesTokenAuthAndDoesNotSubmit(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	user := model.User{Username: "collect-router-user", Status: common.UserStatusEnabled, Quota: 500}
	require.NoError(t, model.DB.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "collectrouterkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 300}
	require.NoError(t, model.DB.Create(&token).Error)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	require.NoError(t, model.DB.Create(&model.Task{TaskID: "owned-task", UserId: user.Id, Platform: "collect-router", Status: model.TaskStatusSuccess}).Error)

	plugin, err := jsplugin.CompilePlugin(`
export const meta = {apiVersion:1,key:"collect-router",name:"Collect Router",version:"1.0.0",author:{name:"Test"},models:["model"],fetchMode:"per_task",routes:[{method:"POST",path:"/probe/v1/fetch",type:"dynamic",decode:"decode",render:"render",missing:"collect"}]};
export const native = {
  decode(ctx) { return {kind:"query",taskIds:ctx.body.value.ids}; },
  render(ctx,tasks) { return {ids:tasks.map(function(task){return task.task_id;}),missed:ctx.missedTaskIds}; },
};
export function buildSubmitRequest(){return {}} export function parseSubmitResponse(){return {taskId:"upstream"}} export function buildQueryRequest(){return {}} export function parseTaskResult(){return {status:"SUCCESS"}}
`, jsplugin.Options{})
	require.NoError(t, err)
	productionHandlers := func(generation *jsplugin.RoutingGeneration, group jsplugin.RouteGroup) []gin.HandlerFunc {
		return productionPluginRouteHandlers(generation, group)
	}
	outer, registry := newPluginRouterTest(t, []*jsplugin.LoadedPlugin{plugin}, productionHandlers)
	outer.NoRoute((&pluginRouteDispatcher{registry: registry}).dispatch)

	request := httptest.NewRequest(http.MethodPost, "/probe/v1/fetch", strings.NewReader(`{"ids":["owned-task","missing-task"]}`))
	request.Header.Set("Authorization", "Bearer collectrouterkey")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	outer.ServeHTTP(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.JSONEq(t, `{"ids":["owned-task"],"missed":["missing-task"]}`, recorder.Body.String())
	var afterUser model.User
	require.NoError(t, model.DB.First(&afterUser, user.Id).Error)
	assert.Equal(t, user.Quota, afterUser.Quota)
	var afterToken model.Token
	require.NoError(t, model.DB.First(&afterToken, token.Id).Error)
	assert.Equal(t, token.RemainQuota, afterToken.RemainQuota)
	var taskCount int64
	require.NoError(t, model.DB.Model(&model.Task{}).Count(&taskCount).Error)
	assert.Equal(t, int64(1), taskCount)

	// The actual production handler chain authenticates before task lookup.
	request = httptest.NewRequest(http.MethodPost, "/probe/v1/fetch", strings.NewReader(`{"ids":["owned-task"]}`))
	request.Header.Set("Authorization", "Bearer invalid-collect-key")
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	outer.ServeHTTP(recorder, request)
	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "owned-task")
}
