package messages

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

// StartupAck is sent by Neuro in response to the client's startup message.
type StartupAck struct {
	Session Session `json:"session"`
}

func (StartupAck) incomingMessage() {}

// Action is sent by Neuro when she attempts to execute a registered action.
type Action struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Data string `json:"data"`
}

func (Action) incomingMessage() {}

// SpeechFinished is sent by Neuro to report speech completion or cancellation.
type SpeechFinished struct {
	IsFinal   bool   `json:"isFinal"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func (SpeechFinished) incomingMessage() {}

// ReregisterAll asks the client to resend all currently registered actions.
type ReregisterAll struct{}

func (ReregisterAll) incomingMessage() {}
