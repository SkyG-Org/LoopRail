package systemone

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

const (
	typeRefusal   = "refusal"
	typePredicate = "predicate"
)

func encodeRequest(format Format, req Request) ([]byte, error) {
	switch format {
	case FormatOpenAI:
		return json.Marshal(openAIRequest(req))
	case FormatGemini:
		input, err := textState(req.State)
		if err != nil {
			return nil, err
		}
		return json.Marshal(struct {
			Model     string              `json:"model"`
			Input     any                 `json:"input"`
			Questions map[string]Question `json:"questions"`
		}{req.Model, input, req.Questions})
	}
	return json.Marshal(req)
}

// textState is the state as Gemini's input takes it: a string as is, and
// anything else as its JSON text.
func textState(state any) (any, error) {
	if _, ok := state.(string); ok {
		return state, nil
	}
	data, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

type openAIQuestion struct {
	Type         string         `json:"type"`
	Name         string         `json:"name"`
	Instructions string         `json:"instructions,omitempty"`
	Choices      []openAIChoice `json:"choices,omitempty"`
	Levels       []openAILevel  `json:"levels,omitempty"`
}

type openAIChoice struct {
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

type openAILevel struct {
	Label string `json:"label"`
}

type openAIInput struct {
	Role    string           `json:"role"`
	Content []openAIJSONPart `json:"content"`
}

type openAIJSONPart struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

func openAIRequest(req Request) any {
	input := req.State
	if _, ok := input.(string); !ok {
		input = []openAIInput{{Role: "user", Content: []openAIJSONPart{{Type: "input_json", Data: req.State}}}}
	}
	questions := make([]openAIQuestion, 0, len(req.Questions))
	for _, name := range slices.Sorted(maps.Keys(req.Questions)) {
		q := req.Questions[name]
		wire := openAIQuestion{Type: q.Type, Name: name, Instructions: q.Instructions}
		switch q.Type {
		case TypeNoul:
			wire.Type = typePredicate
		case TypeChoice:
			for _, value := range slices.Sorted(maps.Keys(q.Choices)) {
				wire.Choices = append(wire.Choices, openAIChoice{Value: value, Description: q.Choices[value]})
			}
		case TypeScore:
			for _, label := range q.Levels {
				wire.Levels = append(wire.Levels, openAILevel{Label: label})
			}
		}
		questions = append(questions, wire)
	}
	return struct {
		Model     string           `json:"model"`
		Input     any              `json:"input"`
		Questions []openAIQuestion `json:"questions"`
	}{req.Model, input, questions}
}

// decoded is a response read from the wire: answers that are not yet
// checked against the questions, each still raw.
type decoded struct {
	model   string
	usage   Usage
	answers map[string]json.RawMessage
}

func decodeWire(format Format, data []byte) (decoded, error) {
	if format == FormatOpenAI {
		var wire struct {
			Model   string            `json:"model"`
			Answers []json.RawMessage `json:"answers"`
			Usage   Usage             `json:"usage"`
		}
		if err := json.Unmarshal(data, &wire); err != nil {
			return decoded{}, err
		}
		out := decoded{model: wire.Model, usage: wire.Usage, answers: map[string]json.RawMessage{}}
		for _, raw := range wire.Answers {
			var named struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &named); err != nil {
				return decoded{}, err
			}
			out.answers[named.Name] = raw
		}
		return out, nil
	}
	var wire struct {
		Model   string                     `json:"model"`
		Answers map[string]json.RawMessage `json:"answers"`
		Usage   Usage                      `json:"usage"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return decoded{}, err
	}
	return decoded{model: wire.Model, usage: wire.Usage, answers: wire.Answers}, nil
}

// refusal is the text of a refusal answer, and whether raw is one.
func refusal(raw json.RawMessage) (string, bool) {
	var wire struct {
		Type    string `json:"type"`
		Refusal string `json:"refusal"`
		Message string `json:"message"`
		Reason  string `json:"reason"`
	}
	if json.Unmarshal(raw, &wire) != nil || wire.Type != typeRefusal {
		return "", false
	}
	for _, text := range []string{wire.Refusal, wire.Message, wire.Reason} {
		if text != "" {
			return text, true
		}
	}
	return "", true
}

func decodeAnswer(format Format, raw json.RawMessage) (Answer, error) {
	switch format {
	case FormatOpenAI:
		return decodeOpenAIAnswer(raw)
	case FormatGemini:
		return decodeLenient(raw)
	}
	var a Answer
	err := json.Unmarshal(raw, &a)
	return a, err
}

// decodeLenient reads a Gemini answer, whose choice and score shapes no live
// call has confirmed: only the value itself is required.
func decodeLenient(raw json.RawMessage) (Answer, error) {
	var wire struct {
		Type          string             `json:"type"`
		Noul          *float64           `json:"noul"`
		Choice        *string            `json:"choice"`
		Score         *float64           `json:"score"`
		Confidence    float64            `json:"confidence"`
		Legend        map[string]any     `json:"legend"`
		Probabilities map[string]float64 `json:"probabilities"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return Answer{}, err
	}
	a := Answer{Type: wire.Type}
	switch wire.Type {
	case TypeNoul:
		if wire.Noul == nil {
			return a, missingField(wire.Type, "noul")
		}
		a.Noul = *wire.Noul
	case TypeChoice:
		if wire.Choice == nil {
			return a, missingField(wire.Type, "choice")
		}
		a.Choice, a.Confidence, a.Probabilities = *wire.Choice, wire.Confidence, wire.Probabilities
	case TypeScore:
		if wire.Score == nil {
			return a, missingField(wire.Type, "score")
		}
		a.Score, a.Confidence, a.Legend, a.Probabilities = *wire.Score, wire.Confidence, wire.Legend, wire.Probabilities
	}
	return a, nil
}

func decodeOpenAIAnswer(raw json.RawMessage) (Answer, error) {
	var wire struct {
		Type          string   `json:"type"`
		Probability   *float64 `json:"probability"`
		Choice        *string  `json:"choice"`
		Score         *float64 `json:"score"`
		Confidence    *float64 `json:"confidence"`
		Probabilities []struct {
			Value       any      `json:"value"`
			Probability *float64 `json:"probability"`
		} `json:"probabilities"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return Answer{}, err
	}
	if wire.Type == typePredicate {
		if wire.Probability == nil {
			return Answer{}, missingField(wire.Type, "probability")
		}
		return Answer{Type: TypeNoul, Noul: *wire.Probability}, nil
	}
	a := Answer{Type: wire.Type}
	if wire.Type != TypeChoice && wire.Type != TypeScore {
		return a, nil
	}
	switch {
	case wire.Type == TypeChoice && wire.Choice == nil:
		return a, missingField(wire.Type, "choice")
	case wire.Type == TypeScore && wire.Score == nil:
		return a, missingField(wire.Type, "score")
	case wire.Confidence == nil:
		return a, missingField(wire.Type, "confidence")
	case wire.Probabilities == nil:
		return a, missingField(wire.Type, "probabilities")
	}
	a.Confidence = *wire.Confidence
	if wire.Choice != nil {
		a.Choice = *wire.Choice
	}
	if wire.Score != nil {
		a.Score = *wire.Score
	}
	a.Probabilities = make(map[string]float64, len(wire.Probabilities))
	for _, p := range wire.Probabilities {
		if p.Probability == nil {
			return a, missingField(wire.Type, "probability in probabilities")
		}
		key, ok := probabilityKey(p.Value)
		if !ok {
			return a, fmt.Errorf("a %s answer has a probability for %v", wire.Type, p.Value)
		}
		a.Probabilities[key] = *p.Probability
	}
	return a, nil
}

// probabilityKey is the key of Answer.Probabilities for a value of a
// probabilities list: a choice's name, or a score's level as its number.
func probabilityKey(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case float64:
		if v == float64(int(v)) {
			return strconv.Itoa(int(v)), true
		}
	}
	return "", false
}

func missingField(answerType, field string) error {
	return fmt.Errorf("a %s answer has no %s", answerType, field)
}
