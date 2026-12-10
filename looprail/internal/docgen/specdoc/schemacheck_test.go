package specdoc

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// checker validates an instance against a draft 2020-12 schema, for the
// keywords looprail.schema.json uses. It fails on any other keyword, so a
// misspelt or new keyword cannot pass unchecked.
type checker struct {
	root map[string]any
}

var annotations = []string{"$schema", "$id", "$comment", "$defs", "title", "description"}

func (c checker) check(s any, v any, path string) []string {
	switch s := s.(type) {
	case bool:
		if !s {
			return []string{path + ": not allowed"}
		}
		return nil
	case map[string]any:
		return c.object(s, v, path)
	}
	return []string{fmt.Sprintf("%s: the schema %v is neither an object nor a boolean", path, s)}
}

func (c checker) object(s map[string]any, v any, path string) []string {
	var errs []string
	add := func(format string, args ...any) {
		errs = append(errs, path+": "+fmt.Sprintf(format, args...))
	}
	obj, isObj := v.(map[string]any)
	arr, isArr := v.([]any)
	str, isStr := v.(string)
	num, isNum := v.(float64)
	for _, k := range slices.Sorted(maps.Keys(s)) {
		kw := s[k]
		switch k {
		case "$ref":
			ref := kw.(string)
			name, ok := strings.CutPrefix(ref, "#/$defs/")
			def, found := c.root["$defs"].(map[string]any)[name]
			if !ok || !found {
				add("cannot resolve $ref %s", ref)
				continue
			}
			errs = append(errs, c.check(def, v, path)...)
		case "type":
			var types []string
			switch t := kw.(type) {
			case string:
				types = []string{t}
			case []any:
				for _, e := range t {
					types = append(types, e.(string))
				}
			}
			if !slices.ContainsFunc(types, func(t string) bool { return hasType(t, v) }) {
				add("%v is not of type %v", v, types)
			}
		case "properties":
			if isObj {
				for name, sub := range kw.(map[string]any) {
					if e, ok := obj[name]; ok {
						errs = append(errs, c.check(sub, e, path+"."+name)...)
					}
				}
			}
		case "additionalProperties":
			if isObj {
				props, _ := s["properties"].(map[string]any)
				for _, name := range slices.Sorted(maps.Keys(obj)) {
					if _, ok := props[name]; !ok {
						errs = append(errs, c.check(kw, obj[name], path+"."+name)...)
					}
				}
			}
		case "propertyNames":
			if isObj {
				for _, name := range slices.Sorted(maps.Keys(obj)) {
					errs = append(errs, c.check(kw, name, path+"."+name+" (key)")...)
				}
			}
		case "required":
			if isObj {
				for _, name := range kw.([]any) {
					if _, ok := obj[name.(string)]; !ok {
						add("%s is required", name)
					}
				}
			}
		case "minProperties":
			if isObj && float64(len(obj)) < kw.(float64) {
				add("has fewer than %v properties", kw)
			}
		case "maxProperties":
			if isObj && float64(len(obj)) > kw.(float64) {
				add("has more than %v properties", kw)
			}
		case "items":
			if isArr {
				for i, e := range arr {
					errs = append(errs, c.check(kw, e, fmt.Sprintf("%s[%d]", path, i))...)
				}
			}
		case "minItems":
			if isArr && float64(len(arr)) < kw.(float64) {
				add("has fewer than %v items", kw)
			}
		case "maxItems":
			if isArr && float64(len(arr)) > kw.(float64) {
				add("has more than %v items", kw)
			}
		case "uniqueItems":
			if isArr && kw.(bool) {
				for i := range arr {
					if slices.IndexFunc(arr[:i], func(e any) bool { return reflect.DeepEqual(e, arr[i]) }) >= 0 {
						add("lists %v twice", arr[i])
					}
				}
			}
		case "minLength":
			if isStr && float64(len([]rune(str))) < kw.(float64) {
				add("is shorter than %v", kw)
			}
		case "pattern":
			if isStr && !regexp.MustCompile(kw.(string)).MatchString(str) {
				add("%q does not match %s", str, kw)
			}
		case "minimum":
			if isNum && num < kw.(float64) {
				add("%v is below %v", num, kw)
			}
		case "maximum":
			if isNum && num > kw.(float64) {
				add("%v is above %v", num, kw)
			}
		case "enum":
			if !slices.ContainsFunc(kw.([]any), func(e any) bool { return reflect.DeepEqual(e, v) }) {
				add("%v is not one of %v", v, kw)
			}
		case "const":
			if !reflect.DeepEqual(kw, v) {
				add("%v is not %v", v, kw)
			}
		case "allOf":
			for _, sub := range kw.([]any) {
				errs = append(errs, c.check(sub, v, path)...)
			}
		case "anyOf":
			var all []string
			ok := false
			for _, sub := range kw.([]any) {
				e := c.check(sub, v, path)
				if len(e) == 0 {
					ok = true
					break
				}
				all = append(all, e...)
			}
			if !ok {
				add("matches none of anyOf: %s", strings.Join(all, "; "))
			}
		case "if":
			branch := s["else"]
			if len(c.check(kw, v, path)) == 0 {
				branch = s["then"]
			}
			if branch != nil {
				errs = append(errs, c.check(branch, v, path)...)
			}
		case "not":
			if len(c.check(kw, v, path)) == 0 {
				add("matches what not forbids")
			}
		case "then", "else":
		default:
			if !slices.Contains(annotations, k) {
				add("the schema uses the keyword %s, which this checker does not know", k)
			}
		}
	}
	return errs
}

func hasType(t string, v any) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == math.Trunc(f)
	case "null":
		return v == nil
	}
	return false
}
