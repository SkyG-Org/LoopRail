package migrate

import "fmt"

var v1_1_0 = Migrator{
	From: "1.0.0",
	To:   "1.1.0",
	Fixes: []Fix{
		specVersion("1.1.0"),
		{ID: "decision-model-default", Auto: true, Find: jevRowsWithoutModel, Apply: setJevModel},
		{ID: "jev-to-typesafe", Auto: true, Find: jevRows, Apply: renameJev},
		{ID: "jev-limit", Auto: true, Find: jevLimit, Apply: renameJevLimit},
		{ID: "jev-limit-both", Find: jevLimitBoth},
	},
}

// The name of the typesafe preset before 1.1.0, and the model a row of it
// that named none ran.
const (
	jevProvider      = "jev"
	typesafeProvider = "typesafe"
	jevDefaultModel  = "jev-latest"
)

// decisionRows lists the llm rows of every decision model, in file order.
func decisionRows(d *Doc) []Key {
	var out []Key
	for _, name := range d.Keys(Key{"decision-models"}) {
		rows := Key{"decision-models", name, "llm"}
		for i := range d.Len(rows) {
			out = append(out, rows.Add(i))
		}
	}
	return out
}

func jevRows(d *Doc) []Place {
	var out []Place
	for _, row := range decisionRows(d) {
		if p, _ := d.GetString(row.Add("provider")); p == jevProvider {
			key := row.Add("provider")
			out = append(out, Place{Key: key, Line: d.Line(key)})
		}
	}
	return out
}

func renameJev(d *Doc, p Place) string {
	_ = d.Set(p.Key, typesafeProvider)
	return fmt.Sprintf("provider %q is now %q", jevProvider, typesafeProvider)
}

// jevRowsWithoutModel finds each jev row that leaves model to the default,
// which 1.1.0 no longer has.
func jevRowsWithoutModel(d *Doc) []Place {
	var out []Place
	for _, row := range decisionRows(d) {
		if p, _ := d.GetString(row.Add("provider")); p == jevProvider && !d.Has(row.Add("model")) {
			out = append(out, Place{Key: row.Add("model"), Line: d.Line(row)})
		}
	}
	return out
}

func setJevModel(d *Doc, p Place) string {
	_ = d.Set(p.Key, jevDefaultModel)
	return fmt.Sprintf("model is %q, the default it had", jevDefaultModel)
}

func jevLimit(d *Doc) []Place {
	key := Key{"limits", "decision-model", jevProvider}
	if !d.Has(key) || d.Has(Key{"limits", "decision-model", typesafeProvider}) {
		return nil
	}
	return []Place{{Key: key, Line: d.Line(key)}}
}

// jevLimitBoth finds a jev limit that jevLimit cannot rename, since the file
// also has a typesafe one: two caps on one provider, which only the author
// can make one.
func jevLimitBoth(d *Doc) []Place {
	key := Key{"limits", "decision-model", jevProvider}
	if !d.Has(key) || !d.Has(Key{"limits", "decision-model", typesafeProvider}) {
		return nil
	}
	return []Place{{Key: key, Line: d.Line(key), Note: fmt.Sprintf(
		"limits.decision-model.%s and limits.decision-model.%s cap one provider: keep the cap you want in limits.decision-model.%s, and take out limits.decision-model.%s",
		jevProvider, typesafeProvider, typesafeProvider, jevProvider)}}
}

func renameJevLimit(d *Doc, p Place) string {
	_ = d.Rename(p.Key, typesafeProvider)
	return fmt.Sprintf("limits.decision-model.%s is now limits.decision-model.%s", jevProvider, typesafeProvider)
}
