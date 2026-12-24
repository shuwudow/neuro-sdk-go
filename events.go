package neuro

import "github.com/shuwudow/neuro-sdk-go/internal/messages"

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
// Character and speech callbacks run on the read goroutine. OnError can run
// on either the read goroutine or the action worker, including concurrently.
// Keep callbacks short and don't call Client.Close synchronously from them.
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
	defer func() { <-c.workerDone }()
	defer close(c.actionCh)
	defer c.cancel()

	for {
		data, err := c.conn.Load().Read(c.loopCtx)
		if err != nil {
			c.reportError(err)
			if c.reconnect() != nil {
				return
			}
			c.reportError(c.reregisterAll(c.loopCtx))
			c.reportError(c.reforce(c.loopCtx))
			continue
		}

		msg, err := messages.Decode(data)
		if err != nil {
			c.reportError(err)
			continue
		}
		if msg == nil {
			// Unrecognized command: silently ignore per Neuro API spec.
			continue
		}

		c.handleMessage(msg)
	}
}

func (c *Client) reportError(err error) {
	if err != nil && c.handlers.OnError != nil {
		c.handlers.OnError(err)
	}
}

func (c *Client) handleMessage(msg messages.IncomingMessage) {
	switch m := msg.(type) {
	case messages.StartupAck:
		c.handleStartupAck(m)
	case messages.SpeechFinished:
		c.handleSpeechFinished(m)
	case messages.ReregisterAll:
		c.reportError(c.reregisterAll(c.loopCtx))
	case messages.Action:
		select {
		case c.actionCh <- m:
		case <-c.loopCtx.Done():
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
