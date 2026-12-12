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
)

type wireEnvelope struct {
	Command string          `json:"command"`
	Game    string          `json:"game"`
	Data    json.RawMessage `json:"data"`
}

type testServer struct {
	url      string
	received chan wireEnvelope
	send     chan string
	closeFn  func()
}

func startTestServer(t *testing.T) *testServer {
	t.Helper()

	received := make(chan wireEnvelope, 32)
	send := make(chan string, 16)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case msg := <-send:
					if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
						return
					}
				}
			}
		}()

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var env wireEnvelope
			if err := json.Unmarshal(data, &env); err == nil {
				received <- env
			}
		}
	}))

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	t.Setenv("NEURO_SDK_WS_URL", wsURL)

	ts := &testServer{
		url:      wsURL,
		received: received,
		send:     send,
		closeFn:  srv.Close,
	}
	t.Cleanup(ts.closeFn)
	return ts
}

func (s *testServer) expectMessage(t *testing.T, wantCommand string) wireEnvelope {
	t.Helper()
	select {
	case env := <-s.received:
		if env.Command != wantCommand {
			t.Fatalf("got command %q, want %q", env.Command, wantCommand)
		}
		return env
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for command %q", wantCommand)
		return wireEnvelope{}
	}
}

func testAction(name, desc string) Action {
	return NewAction(ActionSpec[struct{}, struct{}]{
		Name:        name,
		Description: desc,
	})
}

func TestRegisterAndUnregisterActions(t *testing.T) {
	srv := startTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Dial(ctx, Config{Game: "Test Game"})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	srv.expectMessage(t, "startup")

	// Reject nil action and empty name without mutating registry.
	if err := client.RegisterActions(ctx, testAction("ok", "valid"), nil); err == nil {
		t.Fatal("expected error when registering nil action")
	}
	if a, _ := client.lookupAction("ok"); a != nil {
		t.Fatal("failed RegisterActions call should not partially mutate registry")
	}
	if err := client.RegisterActions(ctx, testAction("  ", "blank")); err == nil {
		t.Fatal("expected error when registering empty action name")
	}

	// Register two actions (including overwriting an existing name in the same call).
	err = client.RegisterActions(ctx,
		testAction("move", "old desc"),
		testAction("move", "move player"),
		testAction("jump", "jump up"),
	)
	if err != nil {
		t.Fatalf("RegisterActions failed: %v", err)
	}

	env := srv.expectMessage(t, "actions/register")
	var regData struct {
		Actions []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(env.Data, &regData); err != nil {
		t.Fatalf("unmarshal register data: %v", err)
	}
	if len(regData.Actions) != 2 {
		t.Fatalf("got %d wire actions, want 2", len(regData.Actions))
	}
	if regData.Actions[0].Name != "move" || regData.Actions[0].Description != "move player" {
		t.Fatalf("unexpected first action: %+v", regData.Actions[0])
	}

	if a, recent := client.lookupAction("move"); a == nil || a.Description() != "move player" || recent {
		t.Fatalf("unexpected lookup for move: action=%v recent=%v", a, recent)
	}

	// Unregister "move" -> removed from active registry, marked recently unregistered.
	if err := client.UnregisterActions(ctx, "move"); err != nil {
		t.Fatalf("UnregisterActions failed: %v", err)
	}
	srv.expectMessage(t, "actions/unregister")

	if a, recent := client.lookupAction("move"); a != nil || !recent {
		t.Fatalf("expected move to be recently unregistered: action=%v recent=%v", a, recent)
	}
	if a, recent := client.lookupAction("never_existed"); a != nil || recent {
		t.Fatalf("expected unknown action not to be marked recent: action=%v recent=%v", a, recent)
	}

	// Simulate TTL expiry.
	client.actionsMu.Lock()
	client.recentlyUnregistered["move"] = time.Now().Add(-recentlyUnregisteredTTL - time.Second)
	client.actionsMu.Unlock()

	if a, recent := client.lookupAction("move"); a != nil || recent {
		t.Fatalf("expected expired recentlyUnregistered entry to return false: action=%v recent=%v", a, recent)
	}

	// Re-registering clears recentlyUnregistered even while still within TTL.
	if err := client.UnregisterActions(ctx, "jump"); err != nil {
		t.Fatalf("UnregisterActions(jump) failed: %v", err)
	}
	srv.expectMessage(t, "actions/unregister")
	if err := client.RegisterActions(ctx, testAction("jump", "jump again")); err != nil {
		t.Fatalf("re-register jump failed: %v", err)
	}
	srv.expectMessage(t, "actions/register")

	if a, recent := client.lookupAction("jump"); a == nil || recent {
		t.Fatalf("expected re-registered jump to be active: action=%v recent=%v", a, recent)
	}

	// Close should best-effort unregister remaining registered actions ("jump").
	if err := client.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	unregEnv := srv.expectMessage(t, "actions/unregister")
	var unregData struct {
		ActionNames []string `json:"action_names"`
	}
	if err := json.Unmarshal(unregEnv.Data, &unregData); err != nil {
		t.Fatalf("unmarshal close unregister data: %v", err)
	}
	if len(unregData.ActionNames) != 1 || unregData.ActionNames[0] != "jump" {
		t.Fatalf("expected Close to unregister [jump], got %v", unregData.ActionNames)
	}
}

func TestReregisterAll(t *testing.T) {
	srv := startTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Dial(ctx, Config{Game: "Test Game"})
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer client.Close()
	srv.expectMessage(t, "startup")

	// With no actions registered, actions/reregister_all should not emit an empty register.
	srv.send <- `{"command":"actions/reregister_all"}`
	select {
	case env := <-srv.received:
		t.Fatalf("expected no message when registry is empty, got %q", env.Command)
	case <-time.After(100 * time.Millisecond):
	}

	if err := client.RegisterActions(ctx, testAction("attack", "attack enemy"), testAction("defend", "raise shield")); err != nil {
		t.Fatalf("RegisterActions failed: %v", err)
	}
	srv.expectMessage(t, "actions/register")

	// Server asks client to reregister all active actions.
	srv.send <- `{"command":"actions/reregister_all"}`
	env := srv.expectMessage(t, "actions/register")

	var regData struct {
		Actions []struct {
			Name string `json:"name"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(env.Data, &regData); err != nil {
		t.Fatalf("unmarshal reregister data: %v", err)
	}
	if len(regData.Actions) != 2 {
		t.Fatalf("got %d reregistered actions, want 2", len(regData.Actions))
	}
	got := map[string]bool{}
	for _, a := range regData.Actions {
		got[a.Name] = true
	}
	if !got["attack"] || !got["defend"] {
		t.Fatalf("expected attack and defend in reregister payload, got %v", got)
	}
}
