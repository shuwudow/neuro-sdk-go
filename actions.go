package neuro

import (
	"context"
	"fmt"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
)

type ActionDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema,omitempty"` // "schema"?
}

func (c *Client) RegisterActions(ctx context.Context, actions []ActionDef) error {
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
