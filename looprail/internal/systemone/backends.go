package systemone

// Format is the wire format a provider speaks.
type Format string

const (
	FormatSystemOne Format = "system-one"
	FormatOpenAI    Format = "openai-decisions"
	FormatGemini    Format = "gemini-decisions"
)

var Formats = []Format{FormatSystemOne, FormatOpenAI, FormatGemini}

// Backend is a provider preset. AuthHeader is the header the key goes in, as
// is; when it is empty the key goes in Authorization as a bearer token.
// MaxQuestions and MaxChoices are 0 when the provider states no cap.
type Backend struct {
	Endpoint     string
	AuthEnv      string
	AuthHeader   string
	Format       Format
	MaxQuestions int
	MaxChoices   int
}

var providers = []string{"typesafe", "commandcode", "opencode", "openrouter", "openai", "google"}

var backends = map[string]Backend{
	"typesafe": {
		Endpoint: "https://api.typesafe.ai/v1/systemone", AuthEnv: "TYPESAFE_API_KEY",
		Format: FormatSystemOne, MaxChoices: MaxChoices,
	},
	"commandcode": {
		Endpoint: "https://api.commandcode.ai/provider/v1/systemone", AuthEnv: "COMMAND_CODE_API_KEY",
		Format: FormatSystemOne, MaxQuestions: 100,
	},
	"opencode": {
		Endpoint: "https://opencode.ai/inference/systemone/v1/systemone", AuthEnv: "OPENCODE_API_KEY",
		Format: FormatSystemOne,
	},
	"openrouter": {
		Endpoint: "https://openrouter.ai/api/v1/systemone", AuthEnv: "OPENROUTER_API_KEY",
		Format: FormatSystemOne,
	},
	"openai": {
		Endpoint: "https://api.openai.com/v1/decisions", AuthEnv: "OPENAI_API_KEY",
		Format: FormatOpenAI, MaxQuestions: 400,
	},
	// No live call has checked the google preset yet.
	"google": {
		Endpoint: "https://generativelanguage.googleapis.com/v1beta/decisions", AuthEnv: "GEMINI_API_KEY",
		AuthHeader: "x-goog-api-key", Format: FormatGemini,
	},
}

func Lookup(provider string) (Backend, bool) {
	b, ok := backends[provider]
	return b, ok
}

// Providers lists the presets' names.
func Providers() []string {
	return append([]string(nil), providers...)
}
