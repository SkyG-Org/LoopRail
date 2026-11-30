package askhuman

// Status is how a question ended.
type Status string

const (
	StatusAnswered  Status = "answered"
	StatusDeclined  Status = "declined"
	StatusCancelled Status = "cancelled"
)

// Guidance is what the tool's result tells the agent when the person gave no
// answer.
const Guidance = "No answer came. Go on with your best judgment and state the assumption you made, or fail if a guess is unsafe."

// Result is what the ask_human tool returns to the agent. Value is the
// answer's value, Text what the person wrote with it, and Files the paths of
// what they uploaded.
type Result struct {
	Status   Status   `json:"status"`
	Value    any      `json:"value,omitempty"`
	Text     string   `json:"text,omitempty"`
	Files    []string `json:"files,omitempty"`
	Guidance string   `json:"guidance,omitempty"`
}

// Answered is the result of an answered question.
func Answered(value any, text string, files []string) Result {
	return Result{Status: StatusAnswered, Value: value, Text: text, Files: files}
}

// Declined is the result of a question the person declined to answer.
func Declined() Result {
	return Result{Status: StatusDeclined, Guidance: Guidance}
}

// Cancelled is the result of a question withdrawn before an answer came.
func Cancelled() Result {
	return Result{Status: StatusCancelled, Guidance: Guidance}
}
