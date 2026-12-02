package messages

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// CmdStartup is shared: sent by the client on connect and acknowledged by the server.
const CmdStartup = "startup"

var (
	ErrNilMessage     = errors.New("outgoing message is nil")
	ErrMissingCommand = errors.New("message missing command")
	ErrNoData         = errors.New("message has no data")
)

type outgoing struct {
	Command string `json:"command"`
	Game    string `json:"game"`
	Data    any    `json:"data,omitempty"`
}

type incoming struct {
	Command string          `json:"command"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// OutgoingMessage is implemented by all client-to-server protocol messages.
type OutgoingMessage interface {
	command() string
}

// IncomingMessage is implemented by all decoded server-to-client messages.
type IncomingMessage interface {
	incomingMessage()
}

// Encode wraps msg in the Neuro API envelope and serializes it as JSON.
func Encode(game string, msg OutgoingMessage) ([]byte, error) {
	if msg == nil {
		return nil, ErrNilMessage
	}

	env := outgoing{
		Command: msg.command(),
		Game:    game,
	}
	switch msg.(type) {
	case Startup, *Startup:
		// Startup has no "data" field per spec.
	default:
		env.Data = msg
	}

	b, err := json.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", env.Command, err)
	}
	return b, nil
}

// Decode parses a raw WebSocket JSON payload into a typed IncomingMessage.
// Unrecognized commands return (nil, nil) so callers can ignore them per spec.
func Decode(raw []byte) (IncomingMessage, error) {
	var env incoming
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode incoming message: %w", err)
	}
	if env.Command == "" {
		return nil, ErrMissingCommand
	}

	switch env.Command {
	case CmdStartup:
		var msg StartupAck
		if err := decodeData(env.Command, env.Data, &msg); err != nil {
			return nil, err
		}
		return msg, nil

	case CmdAction:
		var msg Action
		if err := decodeData(env.Command, env.Data, &msg); err != nil {
			return nil, err
		}
		return msg, nil

	case CmdSpeechFinished:
		var msg SpeechFinished
		if err := decodeData(env.Command, env.Data, &msg); err != nil {
			return nil, err
		}
		return msg, nil

	case CmdActionsReregisterAll:
		return ReregisterAll{}, nil

	default:
		return nil, nil
	}
}

func decodeData(command string, raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return fmt.Errorf("decode %s data: %w", command, ErrNoData)
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("decode %s data: %w", command, err)
	}
	return nil
}
