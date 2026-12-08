package messages

import "encoding/json"

const (
	CmdAction               = "action"
	CmdSpeechFinished       = "speech_finished"
	CmdActionsReregisterAll = "actions/reregister_all"
)

type Session struct {
	SessionID   string `json:"sessionId"`
	CharacterID string `json:"characterId"`
	DisplayName string `json:"displayName"`
}

type StartupAck struct {
	Session Session `json:"session"`
}

func (StartupAck) incomingMessage() {}

type Action struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data,omitempty"`
}

func (Action) incomingMessage() {}

type SpeechFinished struct {
	IsFinal   bool   `json:"isFinal"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func (SpeechFinished) incomingMessage() {}

type ReregisterAll struct{}

func (ReregisterAll) incomingMessage() {}
