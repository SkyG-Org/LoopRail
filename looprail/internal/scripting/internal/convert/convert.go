// Package convert moves values across the Starlark boundary: JSON-shaped Go
// data in, Starlark data out, and back. Only package scripting imports it.
//
// A value is "JSON-safe" when it survives Output, then Result.JSON, then Input
// with no loss. Lossy by design: a Tuple becomes a list, and dict insertion
// order is not kept.
package convert

import "fmt"

// Kind classifies a conversion failure.
type Kind uint8

const (
	KindData Kind = iota + 1
	KindLimit
)

type Error struct {
	Kind  Kind
	Path  string
	Limit string
	Msg   string
}

func (e *Error) Error() string {
	switch {
	case e.Path != "" && e.Msg != "":
		return fmt.Sprintf("%s: %s", e.Path, e.Msg)
	case e.Msg != "":
		return e.Msg
	}
	return fmt.Sprintf("%s%s", e.Limit, e.Path)
}

func dataError(path, format string, a ...any) *Error {
	return &Error{Kind: KindData, Path: path, Msg: fmt.Sprintf(format, a...)}
}
