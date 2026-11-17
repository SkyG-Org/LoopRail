package harness

import (
	"encoding/json"
	"testing"
)

func TestMCPServersGoToTheSession(t *testing.T) {
	s := &Session{spec: Spec{MCPServers: []MCPServer{{Name: "nbot", Command: "/bin/nbot-tools", Args: []string{"tools"}, Env: map[string]string{"B": "2", "A": "1"}}}}}
	got, err := json.Marshal(s.mcpServers())
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"args":["tools"],"command":"/bin/nbot-tools","env":[{"name":"A","value":"1"},{"name":"B","value":"2"}],"name":"nbot"}]`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	none, _ := json.Marshal((&Session{}).mcpServers())
	if string(none) != "[]" {
		t.Fatalf("no servers is %s, want []", none)
	}
}
