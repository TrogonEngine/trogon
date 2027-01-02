//go:build agentapi

package attach

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

type game struct{ core.BasePlugin }

func (game) ID() string { return "test.game" }
func (game) Build(app *core.App) error {
	c, err := core.ParseActionMap([]byte(`{"contexts": [{"name": "play", "enabled": true, "bindings": [{"action": "go", "device": "keyboard", "code": 7}]}]}`))
	app.SetResource(&agent.Playable{About: "A test.", Controls: c, See: func() any { return 1 }})
	return err
}

// An agent finds the game with what is in the folder, also after a restart.
func TestAttach(t *testing.T) {
	dir, err := os.MkdirTemp("", "attach") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	var token string
	for range 2 {
		p, err := New(Config{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- Drive(ctx, core.NewApp(game{}, p), p) }()

		var conn net.Conn
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if conn, err = net.Dial("unix", Socket(dir)); err == nil {
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(TokenFile(dir))
		if err != nil {
			t.Fatal(err)
		}
		var f struct{ Tokens []struct{ Token string } }
		if err := json.Unmarshal(data, &f); err != nil || len(f.Tokens) != 1 || token != "" && token != f.Tokens[0].Token {
			t.Fatalf("the token file changed or is wrong: %v", err)
		}
		token = f.Tokens[0].Token
		r := bufio.NewReader(conn)
		for _, call := range []string{
			fmt.Sprintf(`"session.open","params":{"agent_id":%q,"token":%q,"api_version":%q}`, AgentID, token, agent.APIVersion),
			`"play.do","params":{"steps":[{"hold":["go"],"ticks":5}]}`,
		} {
			fmt.Fprintf(conn, `{"jsonrpc":"2.0","id":1,"method":%s}`+"\n", call)
			line, err := r.ReadString('\n')
			if err != nil || !strings.Contains(line, `"result"`) || strings.Contains(call, "play.do") && !strings.Contains(line, `"ran":5`) {
				t.Fatalf("%v: %s", err, line)
			}
		}
		_ = conn.Close()
		stop()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestAttachNeedsAFolder(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Error("it works without a folder")
	}
	if err := Drive(context.Background(), core.NewApp(), game{}); err == nil {
		t.Error("it drives with another plugin")
	}
}
