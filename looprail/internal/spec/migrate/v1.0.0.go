package migrate

import (
	"fmt"
	"slices"
)

var v1_0_0 = Migrator{
	From: "0.10.0",
	To:   "1.0.0",
	Fixes: []Fix{
		specVersion("1.0.0"),
		{ID: "llm-removed-provider", Find: removedProviders},
	},
}

// specVersion sets [metadata].spec_version to to.
func specVersion(to string) Fix {
	key := Key{"metadata", "spec_version"}
	return Fix{
		ID:   "spec-version",
		Auto: true,
		Find: func(d *Doc) []Place {
			if v, _ := d.GetString(key); v == to {
				return nil
			}
			return []Place{{Key: key, Line: d.Line(key)}}
		},
		Apply: func(d *Doc, p Place) string {
			from, _ := d.GetString(p.Key)
			_ = d.Set(p.Key, to)
			return fmt.Sprintf("spec_version %q is now %q", from, to)
		},
	}
}

// removed is what spec 1.0.0 took out: the backends looprail called itself.
var removed = []string{"ollama", "openai", "openrouter", "openai-compatible", "commandcode", "goinfer"}

// removedProviders finds each llm row of a named agent that names a removed
// provider and would not load: a row that sets command, or whose provider
// is a [harnesses] table of the file, still runs.
func removedProviders(d *Doc) []Place {
	var out []Place
	for _, name := range d.Keys(Key{"agents"}) {
		rows := Key{"agents", name, "llm"}
		for i := range d.Len(rows) {
			row := rows.Add(i)
			provider, _ := d.GetString(row.Add("provider"))
			if !slices.Contains(removed, provider) || d.Has(row.Add("command")) || d.Has(Key{"harnesses", provider}) {
				continue
			}
			out = append(out, Place{
				Key:  row,
				Line: d.Line(row.Add("provider")),
				Note: fmt.Sprintf("provider %q is gone in 1.0.0: run the row on an ACP harness, such as pi or goose, and take out endpoint and auth_env", provider),
			})
		}
	}
	return out
}
