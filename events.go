package neuro

import (
	"fmt"

	"github.com/shuwudow/neuro-sdk-go/internal/messages"
)

type Character struct {
	SessionID   string
	CharacterID string
	DisplayName string
}

type SpeechFinished struct {
	IsFinal   bool
	Cancelled bool
	Reason    string
}

// Handlers groups optional callbacks for incoming events from the Neuro API.
// All fields are optional. Callbacks run on the client's read goroutine in message order;
// avoid blocking indefinitely or calling Client.Close synchronously inside a callback.
type Handlers struct {
	OnCharacterChanged func(Character)
	OnSpeechFinished   func(SpeechFinished)
	OnError            func(error)
}

func (c *Client) Character() (Character, bool) {
	ch := c.character.Load()
	if ch == nil {
		return Character{}, false
	}
	return *ch, true
}

func (c *Client) readLoop() {
	defer close(c.done)
	defer c.cancel()

	for {
		data, err := c.conn.Read(c.loopCtx)
		if err != nil {
			return
		}

		msg, err := messages.Decode(data)
		if err != nil {
			if c.handlers.OnError != nil {
				c.handlers.OnError(err)
			}
			continue
		}
		if msg == nil {
			// Unrecognized command: silently ignore per Neuro API spec.
			continue
		}

		c.handleMessage(msg)
	}
}

func (c *Client) handleMessage(msg messages.IncomingMessage) {
	switch m := msg.(type) {
	case messages.StartupAck:
		c.handleStartupAck(m)
	case messages.SpeechFinished:
		c.handleSpeechFinished(m)
	case messages.ReregisterAll:
		c.handleReregisterAll()
	case messages.Action:
		// Wired up in Part 3.3 once action handling exists.
	}
}

func (c *Client) handleReregisterAll() {
	wireActions := c.snapshotWireActions()
	if len(wireActions) == 0 {
		return
	}

	if err := c.sendMessage(c.loopCtx, messages.ActionsRegister{Actions: wireActions}); err != nil {
		if c.handlers.OnError != nil {
			c.handlers.OnError(fmt.Errorf("neuro: reregister actions: %w", err))
		}
	}
}

func (c *Client) handleStartupAck(msg messages.StartupAck) {
	if msg.Session.CharacterID == "" {
		return
	}

	displayName := msg.Session.DisplayName
	if displayName == "" {
		displayName = msg.Session.CharacterID
	}

	ch := Character{
		SessionID:   msg.Session.SessionID,
		CharacterID: msg.Session.CharacterID,
		DisplayName: displayName,
	}
	c.character.Store(&ch)

	if c.handlers.OnCharacterChanged != nil {
		c.handlers.OnCharacterChanged(ch)
	}
}

func (c *Client) handleSpeechFinished(msg messages.SpeechFinished) {
	if c.handlers.OnSpeechFinished == nil {
		return
	}
	c.handlers.OnSpeechFinished(SpeechFinished{
		IsFinal:   msg.IsFinal,
		Cancelled: msg.Cancelled,
		Reason:    msg.Reason,
	})
}
