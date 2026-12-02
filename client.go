package neuro

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
	"github.com/shuwudow/neuro-sdk-go/internal/websocket"
)

type Config struct {
	Game string
}

// Client is a connection to the Neuro API.
type Client struct {
	conn websocket.Connection
	game string

	closeOnce sync.Once
	closeErr  error
}

// Dial connects to the Neuro API and sends the required startup message.
func Dial(ctx context.Context, config Config) (*Client, error) {
	if ctx == nil {
		return nil, errors.New("neuro: context must not be nil")
	}
	if strings.TrimSpace(config.Game) == "" {
		return nil, errors.New("neuro: game name must not be empty")
	}

	conn, err := websocket.Start(ctx)
	if err != nil {
		// .
		return nil, fmt.Errorf("neuro: dial: %w", err)
	}

	client := &Client{
		conn: *conn,
		game: config.Game,
	}

	if err := client.sendStartup(ctx); err != nil {
		_ = conn.Close("Failed to send startup message")
		return nil, err
	}

	return client, nil
}

func (c *Client) sendStartup(ctx context.Context) error {
	return c.sendMessage(ctx, messages.Startup{})
}

func (c *Client) sendMessage(ctx context.Context, message messages.OutgoingMessage) error {
	encMsg, err := messages.Encode(c.game, message)
	if err != nil {
		return fmt.Errorf("neuro: encode message: %w", err)
	}

	return c.conn.Write(ctx, encMsg)
}
