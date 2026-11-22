package convert

import (
	"encoding/json"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.starlark.net/starlark"
)

const maxInputDepth = 64

// Input converts JSON-shaped Go data into frozen Starlark values. It accepts
// what encoding/json produces with UseNumber, plus native Go ints and floats;
// structs are rejected, so a caller marshals them first.
func Input(v any) (starlark.Value, error) {
	out, err := inputValue(v, "$", 0)
	if err != nil {
		return nil, err
	}
	out.Freeze()
	return out, nil
}

func inputValue(v any, path string, depth int) (starlark.Value, error) {
	if depth > maxInputDepth {
		return nil, dataError(path, "input is nested deeper than %d levels", maxInputDepth)
	}
	switch v := v.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(v), nil
	case string:
		if !utf8.ValidString(v) {
			return nil, dataError(path, "string is not valid UTF-8")
		}
		return starlark.String(v), nil
	case int:
		return starlark.MakeInt64(int64(v)), nil
	case int8:
		return starlark.MakeInt64(int64(v)), nil
	case int16:
		return starlark.MakeInt64(int64(v)), nil
	case int32:
		return starlark.MakeInt64(int64(v)), nil
	case int64:
		return starlark.MakeInt64(v), nil
	case uint:
		return starlark.MakeUint64(uint64(v)), nil
	case uint8:
		return starlark.MakeUint64(uint64(v)), nil
	case uint16:
		return starlark.MakeUint64(uint64(v)), nil
	case uint32:
		return starlark.MakeUint64(uint64(v)), nil
	case uint64:
		return starlark.MakeUint64(v), nil
	case float64:
		return inputFloat(v, path)
	case json.Number:
		return inputNumber(v, path)
	case []any:
		list := starlark.NewList(make([]starlark.Value, 0, len(v)))
		for i, item := range v {
			elem, err := inputValue(item, indexPath(path, i), depth+1)
			if err != nil {
				return nil, err
			}
			if err := list.Append(elem); err != nil {
				return nil, dataError(indexPath(path, i), "%s", err)
			}
		}
		return list, nil
	case map[string]any:
		dict := starlark.NewDict(len(v))
		for _, key := range sortedKeys(v) {
			val, err := inputValue(v[key], fieldPath(path, key), depth+1)
			if err != nil {
				return nil, err
			}
			if err := dict.SetKey(starlark.String(key), val); err != nil {
				return nil, dataError(fieldPath(path, key), "%s", err)
			}
		}
		return dict, nil
	}
	return nil, dataError(path, "%T is not JSON-shaped data (marshal structs to JSON first)", v)
}

func inputFloat(f float64, path string) (starlark.Value, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, dataError(path, "float %v is not representable in JSON", f)
	}
	return starlark.Float(f), nil
}

func inputNumber(n json.Number, path string) (starlark.Value, error) {
	s := string(n)
	if !strings.ContainsAny(s, ".eE") {
		i, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return nil, dataError(path, "%q is not a number", s)
		}
		if i.IsInt64() {
			return starlark.MakeInt64(i.Int64()), nil
		}
		return starlark.MakeBigInt(i), nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, dataError(path, "%q is out of range for a float64", s)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, dataError(path, "%q is not a finite float", s)
	}
	if f == 0 && mantissaNonZero(s) {
		return nil, dataError(path, "%q underflows to zero", s)
	}
	return starlark.Float(f), nil
}

func mantissaNonZero(s string) bool {
	digits := s
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		digits = s[:i]
	}
	return strings.ContainsAny(digits, "123456789")
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func fieldPath(parent, key string) string {
	if isIdentifier(key) {
		return parent + "." + key
	}
	return parent + "[" + quote(key) + "]"
}

func indexPath(parent string, i int) string {
	return parent + "[" + strconv.Itoa(i) + "]"
}

func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}
	return string(b)
}
