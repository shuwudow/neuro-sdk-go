package neuro

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
)

type ActionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema,omitempty"`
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

func (c *Client) RegisterActions(ctx context.Context, actions []ActionDef) error {
	if len(actions) == 0 {
		return nil
	}

	wireActions := make([]messages.ActionDef, len(actions))
	for i, a := range actions {
		wireActions[i] = messages.ActionDef{
			Name:        a.Name,
			Description: a.Description,
			Schema:      a.Schema,
		}
	}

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

	msg := messages.ActionsUnregister{
		ActionNames: actionNames,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return fmt.Errorf("neuro: unregister actions: %w", err)
	}

	return nil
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
