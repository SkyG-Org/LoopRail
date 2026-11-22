package guidedoc

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// telemetryEventsTable lists the fields every event carries, then each event
// and its own fields, from the structs that encode them.
func telemetryEventsTable() (string, error) {
	var b strings.Builder
	b.WriteString("| Event | Sent when |\n| --- | --- |\n")
	for _, e := range telemetry.Events() {
		fmt.Fprintf(&b, "| `%s` | %s |\n", e.Name, e.When)
	}
	b.WriteString("\nEvery event carries these fields, then its own.\n\n")
	if err := fieldsTable(&b, reflect.TypeFor[telemetry.Envelope]()); err != nil {
		return "", err
	}
	for _, e := range telemetry.Events() {
		fmt.Fprintf(&b, "### `%s`\n\n%s\n\n", e.Name, e.When)
		if err := fieldsTable(&b, e.Type); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func fieldsTable(b *strings.Builder, t reflect.Type) error {
	b.WriteString("| Field | Type | What |\n| --- | --- | --- |\n")
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		desc := f.Tag.Get("desc")
		if name == "" || desc == "" {
			return fmt.Errorf("telemetry field %s.%s needs a json and a desc tag", t.Name(), f.Name)
		}
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", name, fieldType(f.Type), desc)
	}
	b.WriteString("\n")
	return nil
}

func fieldType(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		if t.PkgPath() != "" && t.Name() != "string" {
			return "enum"
		}
		return "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "integer"
	case reflect.Bool:
		return "boolean"
	case reflect.Map:
		return "counts by name"
	case reflect.Slice:
		return "list of names"
	}
	return t.Kind().String()
}

func telemetryErrorsTable() string {
	var b strings.Builder
	b.WriteString("| Class | When |\n| --- | --- |\n")
	for _, c := range telemetry.ErrorClasses() {
		fmt.Fprintf(&b, "| `%s` | %s |\n", c.Class, c.When)
	}
	b.WriteString("\n")
	return b.String()
}
