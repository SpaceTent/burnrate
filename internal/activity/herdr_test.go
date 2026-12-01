package activity

import (
	"reflect"
	"testing"
)

func TestParseHerdrSnapshot(t *testing.T) {
	data := []byte(`{"id":"cli:api:snapshot","result":{"snapshot":{
		"workspaces":[{"workspace_id":"w1"},{"workspace_id":"w2"}],
		"panes":[{"pane_id":"w1:p1"},{"pane_id":"w1:p2"},{"pane_id":"w2:p1"}],
		"agents":[{"agent_status":"working"},{"agent_status":"working"},{"agent_status":"blocked","agent":"codex"},{"agent":"claude","agent_status":"working"},{"agent_status":"idle"},{"agent_status":"done"},{"agent_status":"unknown"}]
	},"type":"session_snapshot"}}`)
	got, err := parseHerdrSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	want := HerdrStats{Available: true, Workspaces: 2, Panes: 3, Agents: 7, Working: 3, Blocked: 1, Idle: 1, Done: 1, Attention: map[string]bool{"openai": true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := parseHerdrSnapshot([]byte(`{"error":{"code":"x"}}`)); err == nil {
		t.Fatal("expected an error for a response without a snapshot")
	}
}
