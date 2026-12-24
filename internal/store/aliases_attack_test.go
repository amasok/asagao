package store

import (
	"reflect"
	"testing"
)

// The names moved keep their old values through the store's aliases / internal keys.
func TestE1AliasesKeepValues(t *testing.T) {
	for got, want := range map[string]string{
		keyLastSync: "last_sync", keyEvents: "events:", keyCustomFields: "custom_fields:",
		resultPrefixTask: "gid:", resultPrefixStory: "story:", resultPrefixAttachment: "att:", resultPrefixStatus: "status:", resultPrefixTag: "tag:",
		string(OpUpdateTask): "update_task", string(OpCreateTask): "create_task", string(OpAddComment): "add_comment", string(OpMoveTask): "move_task",
		string(OpPending): "pending", string(OpConflict): "conflict", string(OpFailed): "failed", string(OpSending): "sending",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if !reflect.DeepEqual(gidList([]string{"b", "a", "a"}), []string{"a", "b"}) || normalizeCFValue(3) != float64(3) {
		t.Error("helpers")
	}
	if CustomFieldAPIValue(CFDate, "2024-01-01") == nil {
		t.Error("api value")
	}
}
