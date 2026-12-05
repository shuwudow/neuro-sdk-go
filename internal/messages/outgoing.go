package messages

const (
	CmdContext           = "context"
	CmdSpeechStarted     = "speech/started"
	CmdSpeechEnded       = "speech/ended"
	CmdActionsRegister   = "actions/register"
	CmdActionsUnregister = "actions/unregister"
	CmdActionsForce      = "actions/force"
	CmdActionResult      = "action/result"
)

type Startup struct{}

func (Startup) command() string { return CmdStartup }

type Context struct {
	Message string `json:"message"`
	Silent  bool   `json:"silent"`
}

func (Context) command() string { return CmdContext }

type SpeechStarted struct {
	ID                 string `json:"id"`
	Speaker            string `json:"speaker"`
	Text               string `json:"text,omitempty"`
	ExpectedDurationMs int    `json:"expected_duration_ms,omitempty"`
	Reply              string `json:"reply,omitempty"`
	Responder          string `json:"responder,omitempty"`
}

func (SpeechStarted) command() string { return CmdSpeechStarted }

type SpeechEnded struct {
	ID string `json:"id"`
}

func (SpeechEnded) command() string { return CmdSpeechEnded }

type ActionDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Schema      any    `json:"schema,omitempty"`
}

type ActionsRegister struct {
	Actions []ActionDef `json:"actions"`
}

func (ActionsRegister) command() string { return CmdActionsRegister }

type ActionsUnregister struct {
	ActionNames []string `json:"action_names"`
}

func (ActionsUnregister) command() string { return CmdActionsUnregister }

type ActionsForce struct {
	State            string   `json:"state,omitempty"`
	Query            string   `json:"query"`
	EphemeralContext bool     `json:"ephemeral_context,omitempty"`
	Priority         string   `json:"priority,omitempty"`
	Silent           bool     `json:"silent,omitempty"`
	ActionNames      []string `json:"action_names"`
}

func (ActionsForce) command() string { return CmdActionsForce }

type ActionResult struct {
	ID      string `json:"id"`
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
}

func (ActionResult) command() string { return CmdActionResult }
