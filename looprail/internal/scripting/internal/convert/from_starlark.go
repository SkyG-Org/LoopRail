package convert

import (
	"encoding/json"
	"math"
	"strconv"
	"unicode/utf8"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
)

// Output converts a Starlark value into JSON-shaped Go data and counts the exact
// bytes Result.JSON would write, so an overrun is refused here rather than after
// the whole value exists. maxBytes <= 0 means no cap.
func Output(v starlark.Value, maxBytes, maxDepth int) (any, error) {
	b := &budget{max: maxBytes}
	out, err := outputValue(v, "$", 0, maxDepth, b)
	if err != nil {
		return nil, err
	}
	return out, nil
}

type budget struct {
	n   int
	max int
}

func (b *budget) add(k int) error {
	b.n += k
	if b.max > 0 && b.n > b.max {
		return &Error{Kind: KindLimit, Limit: "output", Msg: "output exceeds the " + strconv.Itoa(b.max) + "-byte limit"}
	}
	return nil
}

func outputValue(v starlark.Value, path string, depth, maxDepth int, b *budget) (any, error) {
	if maxDepth > 0 && depth > maxDepth {
		return nil, dataError(path, "value is nested deeper than %d levels", maxDepth)
	}
	switch v := v.(type) {
	case starlark.NoneType:
		return nil, b.add(4)
	case starlark.Bool:
		n := 5
		if v {
			n = 4
		}
		return bool(v), b.add(n)
	case starlark.String:
		s := string(v)
		if !utf8.ValidString(s) {
			return nil, dataError(path, "string is not valid UTF-8")
		}
		if err := b.add(len(quote(s))); err != nil {
			return nil, err
		}
		return s, nil
	case starlark.Int:
		if i, ok := v.Int64(); ok {
			if err := b.add(len(strconv.FormatInt(i, 10))); err != nil {
				return nil, err
			}
			return i, nil
		}
		big := v.BigInt()
		if err := b.add(len(big.String())); err != nil {
			return nil, err
		}
		return big, nil
	case starlark.Float:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, dataError(path, "float %v cannot be written as JSON", f)
		}
		enc, err := json.Marshal(f)
		if err != nil {
			return nil, dataError(path, "float %v cannot be written as JSON", f)
		}
		if err := b.add(len(enc)); err != nil {
			return nil, err
		}
		return f, nil
	case *starlark.List:
		return outputSequence(v, path, depth, maxDepth, b)
	case starlark.Tuple:
		return outputSequence(v, path, depth, maxDepth, b)
	case *starlark.Dict:
		return outputDict(v, path, depth, maxDepth, b)
	case *starlarkstruct.Struct:
		return outputStruct(v, path, depth, maxDepth, b)
	}
	return nil, dataError(path, "%s cannot be written as JSON", v.Type())
}

func outputSequence(v starlark.Iterable, path string, depth, maxDepth int, b *budget) (any, error) {
	if err := b.add(2); err != nil {
		return nil, err
	}
	out := []any{}
	it := v.Iterate()
	defer it.Done()
	var elem starlark.Value
	for i := 0; it.Next(&elem); i++ {
		if i > 0 {
			if err := b.add(1); err != nil {
				return nil, err
			}
		}
		item, err := outputValue(elem, indexPath(path, i), depth+1, maxDepth, b)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func outputDict(v *starlark.Dict, path string, depth, maxDepth int, b *budget) (any, error) {
	if err := b.add(2); err != nil {
		return nil, err
	}
	out := make(map[string]any, v.Len())
	for i, item := range v.Items() {
		key, ok := item[0].(starlark.String)
		if !ok {
			return nil, dataError(path, "dict key %s (%s) is not a string", item[0].String(), item[0].Type())
		}
		name := string(key)
		if i > 0 {
			if err := b.add(1); err != nil {
				return nil, err
			}
		}
		if err := b.add(len(quote(name)) + 1); err != nil {
			return nil, err
		}
		val, err := outputValue(item[1], fieldPath(path, name), depth+1, maxDepth, b)
		if err != nil {
			return nil, err
		}
		out[name] = val
	}
	return out, nil
}

func outputStruct(v *starlarkstruct.Struct, path string, depth, maxDepth int, b *budget) (any, error) {
	if err := b.add(2); err != nil {
		return nil, err
	}
	names := v.AttrNames()
	out := make(map[string]any, len(names))
	for i, name := range names {
		if i > 0 {
			if err := b.add(1); err != nil {
				return nil, err
			}
		}
		if err := b.add(len(quote(name)) + 1); err != nil {
			return nil, err
		}
		attr, err := v.Attr(name)
		if err != nil {
			return nil, dataError(fieldPath(path, name), "%s", err)
		}
		val, err := outputValue(attr, fieldPath(path, name), depth+1, maxDepth, b)
		if err != nil {
			return nil, err
		}
		out[name] = val
	}
	return out, nil
}
