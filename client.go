package neuro

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
	"github.com/shuwudow/neuro-sdk-go/internal/websocket"
)

type Config struct {
	Game     string
	Handlers Handlers
}

type SpeechReply string

const (
	ReplyNever  SpeechReply = "never"
	ReplyMaybe  SpeechReply = "maybe"
	ReplyAlways SpeechReply = "always"
)

// SpeechStartedOptions describes an in-game spoken dialogue line.
type SpeechStartedOptions struct {
	// If ID field's empty, a unique ID is generated automatically.
	ID               string
	Speaker          string
	Text             string
	ExpectedDuration time.Duration
	Reply            SpeechReply
	Responder        string
}

type Client struct {
	conn *websocket.Connection
	game string

	loopCtx    context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	actionCh   chan messages.Action
	workerDone chan struct{}

	character atomic.Pointer[Character]
	handlers  Handlers

	actionsMu            sync.RWMutex
	actions              map[string]Action
	recentlyUnregistered map[string]time.Time
	lastActionCleanup    time.Time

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
		return nil, fmt.Errorf("neuro: dial: %w", err)
	}

	loopCtx, cancel := context.WithCancel(context.Background())

	client := &Client{
		conn:                 conn,
		game:                 config.Game,
		loopCtx:              loopCtx,
		cancel:               cancel,
		done:                 make(chan struct{}),
		actionCh:             make(chan messages.Action, 16),
		workerDone:           make(chan struct{}),
		handlers:             config.Handlers,
		actions:              make(map[string]Action),
		recentlyUnregistered: make(map[string]time.Time),
	}

	if err := client.sendStartup(ctx); err != nil {
		cancel()
		_ = client.conn.Close("failed to send startup message")
		return nil, err
	}

	go client.actionLoop()
	go client.readLoop()

	return client, nil
}

// Done returns a channel that is closed when the client's background read loop exits.
func (c *Client) Done() <-chan struct{} {
	return c.done
}

func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		if names := c.clearRegisteredActions(); len(names) > 0 {
			unregCtx, unregCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = c.sendMessage(unregCtx, messages.ActionsUnregister{ActionNames: names})
			unregCancel()
		}
		c.closeErr = c.conn.Close("client closed")
		c.cancel()
		<-c.done
	})
	return c.closeErr
}

func (c *Client) SendContext(ctx context.Context, message string, silent bool) error {
	msg := messages.Context{
		Message: message,
		Silent:  silent,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return fmt.Errorf("neuro: send context: %w", err)
	}
	return nil
}

func (c *Client) SpeechStarted(ctx context.Context, opts SpeechStartedOptions) (string, error) {
	if strings.TrimSpace(opts.Speaker) == "" {
		return "", errors.New("neuro: speech started: speaker must not be empty")
	}
	switch opts.Reply {
	case "", ReplyNever, ReplyMaybe, ReplyAlways:
	default:
		return "", fmt.Errorf("neuro: speech started: invalid reply %q", opts.Reply)
	}

	id := opts.ID
	if id == "" {
		id = rand.Text()
	}

	var expectedMs int
	if opts.ExpectedDuration > 0 {
		expectedMs = int(opts.ExpectedDuration.Milliseconds())
	}

	msg := messages.SpeechStarted{
		ID:                 id,
		Speaker:            opts.Speaker,
		Text:               opts.Text,
		ExpectedDurationMs: expectedMs,
		Reply:              string(opts.Reply),
		Responder:          opts.Responder,
	}
	if err := c.sendMessage(ctx, msg); err != nil {
		return "", fmt.Errorf("neuro: speech started: %w", err)
	}
	return id, nil
}

func (c *Client) SpeechEnded(ctx context.Context, id string) error {
	if err := c.sendMessage(ctx, messages.SpeechEnded{ID: id}); err != nil {
		return fmt.Errorf("neuro: speech ended: %w", err)
	}
	return nil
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
