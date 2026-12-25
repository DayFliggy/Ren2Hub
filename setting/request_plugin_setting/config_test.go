package request_plugin_setting

import "testing"

func TestScopeConfirmationMultiplicity(t *testing.T) {
	s := Scope{Models: []string{"a", "a"}, ChannelTypes: []int{1, 1}}
	if s.Equal([]string{"a", "b"}, []int{1, 1}) || s.Equal([]string{"a", "a"}, []int{1, 2}) {
		t.Fatal("duplicate cannot confirm another model or channel")
	}
}
