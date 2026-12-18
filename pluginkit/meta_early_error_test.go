package pluginkit

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeErrorOptInsRequireErrorHook(t *testing.T) {
	base := `export const meta = {apiVersion: 1, key: %q, name: "Early", version: "1.0.0", author: {name: "Test"}, models: ["gpt-5.5"], fetchMode: "per_task", %s routes: [{method: "POST", path: "/v1/jobs", type: "submit", decode: "decodeJob", render: "jobCreated"}]};
export function buildSubmitRequest() { return {url: "https://example.com"}; }
export function parseSubmitResponse() { return {taskId: "one"}; }
export function buildQueryRequest() { return {url: "https://example.com"}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
export const native = {decodeJob() { return {kind: "submit", model: "gpt-5.5", requestBody: {}}; }, jobCreated(_ctx, task) { return task; }, %s};`

	t.Run("accepted with native.error", func(t *testing.T) {
		plugin, err := CompilePlugin(fmt.Sprintf(base, "early-ok", "earlyNativeError: true,", `error() { return {code: "AUTH"}; }`), Options{})
		require.NoError(t, err)
		assert.True(t, plugin.Meta.EarlyNativeError)
	})
	t.Run("rejected without native.error", func(t *testing.T) {
		_, err := CompilePlugin(fmt.Sprintf(base, "early-missing", "earlyNativeError: true,", ""), Options{})
		require.ErrorContains(t, err, "earlyNativeError requires native.error")
	})
	t.Run("nonboolean rejected", func(t *testing.T) {
		_, err := CompilePlugin(fmt.Sprintf(base, "early-type", `earlyNativeError: "yes",`, `error() { return {}; }`), Options{})
		require.ErrorContains(t, err, "earlyNativeError must be a boolean")
	})
	t.Run("provider rejected", func(t *testing.T) {
		_, err := CompilePlugin(`export const meta = {apiVersion: 1, key: "provider-early", name: "Provider", version: "1.0.0", author: {name: "Test"}, earlyNativeError: true, relay: [{incoming_path: "/v1/chat/completions", upstream_path: "/chat"}]}; export const native = {error() { return {}; }};`, Options{})
		require.ErrorContains(t, err, "meta earlyNativeError belongs to the task part")
	})
}
