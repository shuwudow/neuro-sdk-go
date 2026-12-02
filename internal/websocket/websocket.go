package websocket

import (
	"context"
	"fmt"
	"os"

	"github.com/coder/websocket"
)

type Connection struct {
	conn *websocket.Conn
}

func Start(ctx context.Context) (*Connection, error) {
	conn := &Connection{}
	u := os.Getenv("NEURO_SDK_WS_URL")

	if u == "" {
		return nil, fmt.Errorf("NEURO_SDK_WS_URL is not set")
	}

	c, _, err := websocket.Dial(ctx, u, nil)

	if err != nil {
		return nil, fmt.Errorf("error connecting to websocket: %w", err)
	}

	conn.conn = c

	return conn, nil
}

func (c *Connection) Write(ctx context.Context, message []byte) error {
	return c.conn.Write(ctx, websocket.MessageText, message)
}

func (c *Connection) Close(msg string) error {
	return c.conn.Close(websocket.StatusNormalClosure, msg)
}
