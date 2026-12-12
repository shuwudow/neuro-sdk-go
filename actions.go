package neuro

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
)

const (
	vedalFaultSuffix        = " (This is probably not your fault, blame Vedal.)"
	modFaultSuffix          = " (This is probably not your fault, blame the game integration.)"
	recentlyUnregisteredTTL = 10 * time.Second
)

// Result is the validation outcome of an action sent back to Neuro via action/result.
type Result struct {
	Success bool
	Message string
}

func Success() Result {
	return Result{Success: true}
}

func SuccessWithMessage(message string) Result {
	return Result{Success: true, Message: message}
}

func Failure(reason string) Result {
	return Result{Success: false, Message: reason}
}

func VedalFailure(reason string) Result {
	return Failure(reason + vedalFaultSuffix)
}

func ModFailure(reason string) Result {
	return Failure(reason + modFaultSuffix)
}

// Action is implemented by commands that Neuro can invoke.
// Validate runs before action/result is sent; Execute runs after if validation succeeded.
type Action interface {
	Name() string
	Description() string
	Schema() map[string]any
	Validate(ctx context.Context, data json.RawMessage) (state any, res Result)
	Execute(ctx context.Context, state any)
}

// ActionSpec configures a generic action created with NewAction.
// P is the JSON parameter struct decoded from Neuro's request;
// S is the validated state passed from Validate to Execute.
type ActionSpec[P, S any] struct {
	Name        string
	Description string
	Schema      map[string]any
	Validate    func(ctx context.Context, params P) (S, Result)
	Execute     func(ctx context.Context, state S)
}

type funcAction[P, S any] struct {
	spec ActionSpec[P, S]
}

// NewAction constructs an Action with typed JSON parameter decoding and typed Validate->Execute state.
func NewAction[P, S any](spec ActionSpec[P, S]) Action {
	return &funcAction[P, S]{spec: spec}
}

func (a *funcAction[P, S]) Name() string           { return a.spec.Name }
func (a *funcAction[P, S]) Description() string    { return a.spec.Description }
func (a *funcAction[P, S]) Schema() map[string]any { return a.spec.Schema }

func (a *funcAction[P, S]) Validate(ctx context.Context, data json.RawMessage) (any, Result) {
	var params P
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && string(trimmed) != "null" {
		if err := json.Unmarshal(trimmed, &params); err != nil {
			return nil, Failure(fmt.Sprintf("Action failed. Invalid action parameters: %v", err))
		}
	}

	if a.spec.Validate == nil {
		var zero S
		return zero, Success()
	}

	return a.spec.Validate(ctx, params)
}

func (a *funcAction[P, S]) Execute(ctx context.Context, state any) {
	if a.spec.Execute == nil {
		return
	}
	typed, _ := state.(S)
	a.spec.Execute(ctx, typed)
}

type ForcePriority string

const (
	PriorityLow      ForcePriority = "low"
	PriorityMedium   ForcePriority = "medium"
	PriorityHigh     ForcePriority = "high"
	PriorityCritical ForcePriority = "critical"
)

type ForceOptions struct {
	State            string
	Query            string
	EphemeralContext bool
	Priority         ForcePriority
	Silent           bool
	ActionNames      []string
}

func (c *Client) RegisterActions(ctx context.Context, actions ...Action) error {
	if len(actions) == 0 {
		return nil
	}

	wireActions := make([]messages.ActionDef, 0, len(actions))
	indexByName := make(map[string]int, len(actions))
	for _, a := range actions {
		if a == nil {
			return errors.New("neuro: register actions: action must not be nil")
		}
		name := a.Name()
		if strings.TrimSpace(name) == "" {
			return errors.New("neuro: register actions: action name must not be empty")
		}

		def := messages.ActionDef{
			Name:        name,
			Description: a.Description(),
			Schema:      a.Schema(),
		}
		if idx, exists := indexByName[name]; exists {
			wireActions[idx] = def
		} else {
			indexByName[name] = len(wireActions)
			wireActions = append(wireActions, def)
		}
	}

	now := time.Now()
	c.actionsMu.Lock()
	c.pruneRecentlyUnregisteredLocked(now)
	for _, a := range actions {
		name := a.Name()
		c.actions[name] = a
		delete(c.recentlyUnregistered, name)
	}
	c.actionsMu.Unlock()

	msg := messages.ActionsRegister{
		Actions: wireActions,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return fmt.Errorf("neuro: register actions: %w", err)
	}

	return nil
}

func (c *Client) UnregisterActions(ctx context.Context, actionNames ...string) error {
	if len(actionNames) == 0 {
		return nil
	}

	now := time.Now()
	c.actionsMu.Lock()
	c.pruneRecentlyUnregisteredLocked(now)
	for _, name := range actionNames {
		if _, exists := c.actions[name]; exists {
			delete(c.actions, name)
			c.recentlyUnregistered[name] = now
		}
	}
	c.actionsMu.Unlock()

	msg := messages.ActionsUnregister{
		ActionNames: actionNames,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return fmt.Errorf("neuro: unregister actions: %w", err)
	}

	return nil
}

func (c *Client) lookupAction(name string) (action Action, recentlyUnregistered bool) {
	c.actionsMu.RLock()
	defer c.actionsMu.RUnlock()

	if a, ok := c.actions[name]; ok {
		return a, false
	}
	if ts, ok := c.recentlyUnregistered[name]; ok && time.Since(ts) < recentlyUnregisteredTTL {
		return nil, true
	}
	return nil, false
}

func (c *Client) snapshotWireActions() []messages.ActionDef {
	c.actionsMu.RLock()
	defer c.actionsMu.RUnlock()

	if len(c.actions) == 0 {
		return nil
	}

	wireActions := make([]messages.ActionDef, 0, len(c.actions))
	for _, a := range c.actions {
		wireActions = append(wireActions, messages.ActionDef{
			Name:        a.Name(),
			Description: a.Description(),
			Schema:      a.Schema(),
		})
	}
	return wireActions
}

func (c *Client) takeRegisteredActionNames() []string {
	c.actionsMu.Lock()
	defer c.actionsMu.Unlock()

	if len(c.actions) == 0 {
		clear(c.recentlyUnregistered)
		return nil
	}

	names := make([]string, 0, len(c.actions))
	for name := range c.actions {
		names = append(names, name)
	}
	clear(c.actions)
	clear(c.recentlyUnregistered)
	return names
}

func (c *Client) pruneRecentlyUnregisteredLocked(now time.Time) {
	for name, ts := range c.recentlyUnregistered {
		if now.Sub(ts) >= recentlyUnregisteredTTL {
			delete(c.recentlyUnregistered, name)
		}
	}
}

// ForceActions prompts Neuro to execute one of the listed actions
// Response speed depends on the selected priority of the action.
func (c *Client) ForceActions(ctx context.Context, opts ForceOptions) error {
	if strings.TrimSpace(opts.Query) == "" {
		return errors.New("neuro: force actions: query must not be empty")
	}
	if len(opts.ActionNames) == 0 {
		return errors.New("neuro: force actions: at least one action name is required")
	}
	switch opts.Priority {
	case "", PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
	default:
		return fmt.Errorf("neuro: force actions: invalid priority %q", opts.Priority)
	}

	msg := messages.ActionsForce{
		State:            opts.State,
		Query:            opts.Query,
		EphemeralContext: opts.EphemeralContext,
		Priority:         string(opts.Priority),
		Silent:           opts.Silent,
		ActionNames:      opts.ActionNames,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return fmt.Errorf("neuro: force actions: %w", err)
	}

	return nil
}
