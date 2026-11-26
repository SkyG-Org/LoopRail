package content

import (
	"encoding/json"
	"fmt"
	"os"
)

// StartState is the state a run of a step, or of an item, saw at its
// start, from the start-state.json a step event's start_state names.
func (r *Reader) StartState(rel string) (map[string]any, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, gone(rel, err)
	}
	var st map[string]any
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	if st == nil {
		st = map[string]any{}
	}
	return st, nil
}
