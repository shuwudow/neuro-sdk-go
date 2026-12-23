package neuro

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
	"github.com/shuwudow/neuro-sdk-go/internal/schema"
)

const (
	vedalFaultSuffix           = " (This is probably not your fault, blame Vedal.)"
	modFaultSuffix             = " (This is probably not your fault, blame the game integration.)"
	recentlyUnregisteredWindow = 10 * time.Second

	errActionMissingName  = "Action failed. Missing command field 'name'."
	errActionUnregistered = "This action has been recently unregistered and can no longer be used."
	errActionInvalidJSON  = "Action failed. Could not parse action parameters from JSON."
)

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

// Action is a command that Neuro can invoke.
type Action struct {
	Name        string
	Description string
	Schema      map[string]any

	// Handle validates data and returns the Result sent to Neuro.
	// If successful, the returned func (may be nil) runs after the result is sent.
	// Don't call Client.Close() inside the Handle.
	Handle func(ctx context.Context, data json.RawMessage) (Result, func())
}

// NewAction builds an action from a typed handler. T must be a struct.
// Fields are required unless tagged with json:",omitempty" or json:",omitzero".
// Use neuro:"min=1,max=10" on numbers or neuro:"enum=sword|shield" on strings.
// Invalid parameters fail the action before handle runs. Treat the generated
// Schema as read-only so it stays in sync with the local validator.
func NewAction[T any](name, description string, handle func(context.Context, T) (Result, func())) (Action, error) {
	if handle == nil {
		return Action{}, fmt.Errorf("neuro: new action %q: handle must not be nil", name)
	}
	s, err := schema.For[T]()
	if err != nil {
		return Action{}, fmt.Errorf("neuro: new action %q: %w", name, err)
	}

	return Action{
		Name:        name,
		Description: description,
		Schema:      s.Definition,
		Handle: func(ctx context.Context, data json.RawMessage) (Result, func()) {
			params, err := s.Decode(data)
			if err != nil {
				return Failure(fmt.Sprintf("Action failed. Invalid parameters: %v", err)), nil
			}
			return handle(ctx, params)
		},
	}, nil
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

func toWireAction(a Action) messages.ActionDef {
	return messages.ActionDef{
		Name:        a.Name,
		Description: a.Description,
		Schema:      a.Schema,
	}
}

func (c *Client) RegisterActions(ctx context.Context, actions []Action) error {
	if len(actions) == 0 {
		return nil
	}

	wireActions := make([]messages.ActionDef, len(actions))
	for i, a := range actions {
		if strings.TrimSpace(a.Name) == "" {
			return fmt.Errorf("neuro: register actions: action at index %d has an empty name", i)
		}
		if a.Handle == nil {
			return fmt.Errorf("neuro: register actions: action %q has no Handle func", a.Name)
		}
		wireActions[i] = toWireAction(a)
	}

	c.actionsMu.Lock()
	for _, a := range actions {
		c.actions[a.Name] = a
		delete(c.recentlyUnregistered, a.Name)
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

func (c *Client) UnregisterActions(ctx context.Context, actionNames []string) error {
	if len(actionNames) == 0 {
		return nil
	}

	c.actionsMu.Lock()
	now := time.Now()
	for _, name := range actionNames {
		if _, exists := c.actions[name]; exists {
			delete(c.actions, name)
			c.recentlyUnregistered[name] = now
		}
	}
	c.cleanupUnregistered(now)
	c.actionsMu.Unlock()

	msg := messages.ActionsUnregister{
		ActionNames: actionNames,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return fmt.Errorf("neuro: unregister actions: %w", err)
	}

	return nil
}

func (c *Client) lookupAction(name string) (Action, error) {
	c.actionsMu.RLock()
	defer c.actionsMu.RUnlock()

	if a, ok := c.actions[name]; ok {
		return a, nil
	}
	if unregAt, ok := c.recentlyUnregistered[name]; ok && time.Since(unregAt) < recentlyUnregisteredWindow {
		return Action{}, errors.New(errActionUnregistered)
	}
	return Action{}, fmt.Errorf("Action failed. Unknown action '%s'.", name)
}

func (c *Client) reregisterAll(ctx context.Context) error {
	c.actionsMu.RLock()
	wireActions := make([]messages.ActionDef, 0, len(c.actions))
	for _, a := range c.actions {
		wireActions = append(wireActions, toWireAction(a))
	}
	c.actionsMu.RUnlock()

	if len(wireActions) == 0 {
		return nil
	}

	if err := c.sendMessage(ctx, messages.ActionsRegister{Actions: wireActions}); err != nil {
		return fmt.Errorf("neuro: reregister actions: %w", err)
	}
	return nil
}

func (c *Client) clearRegisteredActions() []string {
	c.actionsMu.Lock()
	defer c.actionsMu.Unlock()

	if len(c.actions) == 0 {
		return nil
	}
	names := make([]string, 0, len(c.actions))
	for name := range c.actions {
		names = append(names, name)
	}
	clear(c.actions)
	return names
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

func (c *Client) actionLoop() {
	defer close(c.workerDone)
	for msg := range c.actionCh {
		if c.loopCtx.Err() != nil {
			return
		}
		c.handleAction(msg)
	}
}

func (c *Client) handleAction(msg messages.Action) {
	if msg.ID == "" {
		c.reportError(errors.New("neuro: incoming action missing 'id'"))
		return
	}

	if msg.Name == "" {
		_ = c.sendActionResult(c.loopCtx, msg.ID, VedalFailure(errActionMissingName))
		return
	}

	action, err := c.lookupAction(msg.Name)
	if err != nil {
		_ = c.sendActionResult(c.loopCtx, msg.ID, Failure(err.Error()))
		return
	}

	data, err := parseActionData(msg.Data)
	if err != nil {
		_ = c.sendActionResult(c.loopCtx, msg.ID, Failure(errActionInvalidJSON))
		return
	}

	validated := false
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if !validated {
			_ = c.sendActionResult(c.loopCtx, msg.ID, Failure(fmt.Sprintf("Action failed. Caught panic: %v", r)))
			return
		}
		c.reportError(fmt.Errorf("neuro: action %q panicked after result was validated: %v", action.Name, r))
	}()

	res, execute := action.Handle(c.loopCtx, data)
	validated = true
	if err := c.sendActionResult(c.loopCtx, msg.ID, res); err != nil {
		return
	}
	if res.Success && execute != nil {
		execute()
	}
}

func (c *Client) sendActionResult(ctx context.Context, id string, res Result) error {
	msg := messages.ActionResult{
		ID:      id,
		Success: res.Success,
		Message: res.Message,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		err = fmt.Errorf("neuro: send action result: %w", err)
		c.reportError(err)
		return err
	}
	return nil
}

// Must have mutex locked
func (c *Client) cleanupUnregistered(now time.Time) {
	if now.Sub(c.lastActionCleanup) < time.Minute {
		return
	}
	maps.DeleteFunc(c.recentlyUnregistered, func(_ string, at time.Time) bool {
		return now.Sub(at) >= recentlyUnregisteredWindow
	})
	c.lastActionCleanup = now
}

func parseActionData(raw json.RawMessage) (json.RawMessage, error) {
	emptyObject := json.RawMessage("{}")

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return emptyObject, nil
	}

	var encoded string
	if err := json.Unmarshal(trimmed, &encoded); err != nil {
		return nil, err
	}

	inner := bytes.TrimSpace([]byte(encoded))
	if len(inner) == 0 || string(inner) == "null" {
		return emptyObject, nil
	}
	if !json.Valid(inner) {
		return nil, errors.New("invalid json")
	}

	return json.RawMessage(inner), nil
}
