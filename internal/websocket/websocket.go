package websocket

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/coder/websocket"
)

type Connection struct {
	conn *websocket.Conn
}

func Start(ctx context.Context) (*Connection, error) {
	u := os.Getenv("NEURO_SDK_WS_URL")

	if u == "" {
		return nil, errors.New("NEURO_SDK_WS_URL is not set")
	}

	c, _, err := websocket.Dial(ctx, u, nil)

	if err != nil {
		return nil, fmt.Errorf("error connecting to websocket: %w", err)
	}

	return &Connection{conn: c}, nil
}

func (c *Connection) Read(ctx context.Context) ([]byte, error) {
	_, data, err := c.conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (c *Connection) Write(ctx context.Context, message []byte) error {
	return c.conn.Write(ctx, websocket.MessageText, message)
}

func (c *Connection) Close(msg string) error {
	return c.conn.Close(websocket.StatusNormalClosure, msg)
}
