package harness

import (
	"fmt"
	"slices"
	"strings"
)

// Recipe is the argv of an ACP harness looprail knows by its provider name.
type Recipe struct {
	Provider string
	Command  []string
}

var recipes = []Recipe{
	{Provider: "claude", Command: []string{"claude-agent-acp"}},
	{Provider: "codex", Command: []string{"codex-acp"}},
	{Provider: "grok", Command: []string{"grok", "agent", "stdio"}},
	{Provider: "goose", Command: []string{"goose", "acp"}},
	{Provider: "pi", Command: []string{"pi-acp"}},
}

// Recipes are the built-in ACP harnesses, in a fixed order.
func Recipes() []Recipe {
	out := make([]Recipe, len(recipes))
	for i, r := range recipes {
		out[i] = Recipe{Provider: r.Provider, Command: slices.Clone(r.Command)}
	}
	return out
}

// ResolveCommand works out the argv to start. An explicit command wins,
// then the extra harness of that name, then the built-in recipe.
func ResolveCommand(provider string, command []string, extra map[string][]string) ([]string, error) {
	if len(command) > 0 {
		return slices.Clone(command), nil
	}
	if cmd, ok := extra[provider]; ok && len(cmd) > 0 {
		return slices.Clone(cmd), nil
	}
	for _, r := range recipes {
		if r.Provider == provider {
			return slices.Clone(r.Command), nil
		}
	}
	return nil, fmt.Errorf("provider %q has no harness: use one of %s, or add [harnesses.%s] with a command", provider, strings.Join(Providers(), ", "), provider)
}

// Providers are the provider names of the built-in recipes, in recipe order.
func Providers() []string {
	names := make([]string, len(recipes))
	for i, r := range recipes {
		names[i] = r.Provider
	}
	return names
}
