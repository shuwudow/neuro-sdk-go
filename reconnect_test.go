package neuro

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func dialTestServer(t *testing.T) (*Client, <-chan *websocket.Conn) {
	t.Helper()

	var client *Client
	t.Cleanup(func() {
		if client != nil {
			_ = client.Close()
		}
	})

	conns := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn, err := websocket.Accept(w, r, nil); err == nil {
			t.Cleanup(func() { _ = conn.CloseNow() })
			conns <- conn
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("NEURO_SDK_WS_URL", "ws"+strings.TrimPrefix(server.URL, "http"))

	var err error
	client, err = Dial(t.Context(), Config{Game: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return client, conns
}

func expect(t *testing.T, conn *websocket.Conn, commands ...string) string {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var msg struct {
		Command string          `json:"command"`
		Data    json.RawMessage `json:"data"`
	}
	for _, want := range commands {
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatalf("waiting for %s: %v", want, err)
		}
		if msg.Command != want {
			t.Fatalf("got %s, want %s", msg.Command, want)
		}
	}
	return string(msg.Data)
}

func sendAction(t *testing.T, conn *websocket.Conn, id string) {
	t.Helper()
	err := wsjson.Write(t.Context(), conn, map[string]any{
		"command": "action",
		"data":    map[string]string{"id": id, "name": "jump"},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReconnectRestoresForcedWindow(t *testing.T) {
	client, conns := dialTestServer(t)
	first := <-conns

	executed := make(chan struct{})
	window, err := client.OpenActionWindow(t.Context(), WindowOptions{
		Actions: []Action{{Name: "jump", Handle: func(context.Context, json.RawMessage) (Result, func()) {
			return Success(), func() { close(executed) }
		}}},
		Force: ForceOptions{Query: "Jump?"},
	})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, first, "startup", "actions/register", "actions/force")
	_ = first.CloseNow()

	second := <-conns
	expect(t, second, "startup", "actions/register", "actions/force")
	sendAction(t, second, "1")
	expect(t, second, "actions/unregister", "action/result")
	<-window.Done()
	<-executed
	_ = second.CloseNow()

	third := <-conns
	expect(t, third, "startup")
	if err := client.SendContext(t.Context(), "hello", true); err != nil {
		t.Fatal(err)
	}
	expect(t, third, "context")
}

func TestReconnectSendsForceMissedDuringOutage(t *testing.T) {
	client, conns := dialTestServer(t)
	first := <-conns

	_, err := client.OpenActionWindow(t.Context(), WindowOptions{
		Actions: []Action{{Name: "jump", Handle: func(context.Context, json.RawMessage) (Result, func()) {
			return Success(), nil
		}}},
		Force:      ForceOptions{Query: "Jump?"},
		ForceAfter: 300 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, first, "startup", "actions/register")
	_ = first.CloseNow()

	expect(t, <-conns, "startup", "actions/register", "actions/force")
}

func TestCloseStopsReconnect(t *testing.T) {
	client, conns := dialTestServer(t)
	_ = (<-conns).CloseNow()
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	_ = client.Close()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Close took %v while waiting to reconnect", elapsed)
	}
	<-client.Done()

	select {
	case <-conns:
		t.Fatal("reconnected after Close")
	case <-time.After(1500 * time.Millisecond):
	}
}

func TestReconnectForcesOnlyLatestWindow(t *testing.T) {
	client, conns := dialTestServer(t)
	first := <-conns
	expect(t, first, "startup")

	for _, name := range []string{"jump", "duck"} {
		_, err := client.OpenActionWindow(t.Context(), WindowOptions{
			Actions: []Action{{Name: name, Handle: func(context.Context, json.RawMessage) (Result, func()) {
				return Success(), nil
			}}},
			Force: ForceOptions{Query: "Now?"},
		})
		if err != nil {
			t.Fatal(err)
		}
		expect(t, first, "actions/register", "actions/force")
	}
	_ = first.CloseNow()

	second := <-conns
	expect(t, second, "startup", "actions/register")
	if force := expect(t, second, "actions/force"); !strings.Contains(force, `"action_names":["duck"]`) {
		t.Fatalf("forced the wrong window: %s", force)
	}
	if err := client.SendContext(t.Context(), "hello", true); err != nil {
		t.Fatal(err)
	}
	expect(t, second, "context")
}
