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

// Startup informs Neuro that the game has started and clears previously registered actions.
type Startup struct{}

func (Startup) command() string { return CmdStartup }

// Context sends a plaintext game update to Neuro.
type Context struct {
	Message string `json:"message"`
	Silent  bool   `json:"silent"`
}

func (Context) command() string { return CmdContext }

// SpeechStarted reports that an in-game spoken dialogue line has begun.
type SpeechStarted struct {
	ID                 string `json:"id"`
	Speaker            string `json:"speaker"`
	Text               string `json:"text,omitempty"`
	ExpectedDurationMs int    `json:"expected_duration_ms,omitempty"`
	Reply              string `json:"reply,omitempty"`
	Responder          string `json:"responder,omitempty"`
}

func (SpeechStarted) command() string { return CmdSpeechStarted }

// SpeechEnded reports that a previously started dialogue line has ended.
type SpeechEnded struct {
	ID string `json:"id"`
}

func (SpeechEnded) command() string { return CmdSpeechEnded }

// ActionDef is the wire representation of a single registerable action.
type ActionDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Schema      any    `json:"schema,omitempty"`
}

// ActionsRegister registers one or more actions for Neuro to call.
type ActionsRegister struct {
	Actions []ActionDef `json:"actions"`
}

func (ActionsRegister) command() string { return CmdActionsRegister }

// ActionsUnregister unregisters one or more actions by name.
type ActionsUnregister struct {
	ActionNames []string `json:"action_names"`
}

func (ActionsUnregister) command() string { return CmdActionsUnregister }

// ActionsForce prompts Neuro to execute one of the listed actions.
type ActionsForce struct {
	State            string   `json:"state,omitempty"`
	Query            string   `json:"query"`
	EphemeralContext bool     `json:"ephemeral_context,omitempty"`
	Priority         string   `json:"priority,omitempty"`
	Silent           bool     `json:"silent,omitempty"`
	ActionNames      []string `json:"action_names"`
}

func (ActionsForce) command() string { return CmdActionsForce }

// ActionResult reports the validation outcome of an incoming Action back to Neuro.
type ActionResult struct {
	ID      string `json:"id"`
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
}

func (ActionResult) command() string { return CmdActionResult }
