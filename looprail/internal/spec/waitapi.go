package spec

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// The defaults of until.api (LRP-0045): the pause between an answer and
// the next request, and how many requests in a row may get no answer.
const (
	DefaultPoll          = 30 * time.Second
	DefaultMaxUnanswered = 5
)

// MinPoll is the shortest poll until.api may set.
const MinPoll = time.Second

// waitAPIKeys are the fields of until.api's table, and waitTestKeys those of
// a test, done or fail.
var (
	waitAPIKeys  = []string{"url", "method", "headers", "body", "poll", "wait_status", "fail_status", "max_unanswered", "done", "fail"}
	waitTestKeys = []string{"status", "json", "in"}
)

// WaitAPI is until.api (LRP-0045): the request of an api step, sent again
// and again, and the tests each answer is put to. It decodes itself from
// until's table, so its fields' tags only name them in the schema.
type WaitAPI struct {
	URL           string            `toml:"url"`
	Method        string            `toml:"method"`
	Headers       map[string]string `toml:"headers"`
	Body          any               `toml:"body"`
	Poll          string            `toml:"poll"`
	WaitStatus    []int             `toml:"wait_status"`
	FailStatus    []int             `toml:"fail_status"`
	MaxUnanswered int               `toml:"max_unanswered"`
	Done          *WaitTest         `toml:"done"`
	Fail          *WaitTest         `toml:"fail"`

	// URLT and HeadersT are the url and the headers, parsed, once the file
	// is validated.
	URLT     tmpl.Template            `toml:"-"`
	HeadersT map[string]tmpl.Template `toml:"-"`

	// set names the keys the table sets, and problems holds what is wrong
	// with its shape, found as it decoded.
	set      []string
	problems []waitProblem
}

// WaitTest is a test on an answer, until.api's done or fail: it holds when
// every part it sets holds.
type WaitTest struct {
	Status []int  `toml:"status"`
	JSON   string `toml:"json"`
	In     []any  `toml:"in"`

	set []string
}

// PollEvery is the pause between an answer and the next request.
func (a *WaitAPI) PollEvery() time.Duration {
	if d, ok := parseDuration(a.Poll); ok {
		return d
	}
	return DefaultPoll
}

// Unanswered is how many requests in a row may get no answer before the
// step fails.
func (a *WaitAPI) Unanswered() int {
	if a.MaxUnanswered > 0 {
		return a.MaxUnanswered
	}
	return DefaultMaxUnanswered
}

func (a *WaitAPI) problem(key string, r *rules.Rule, msg string) {
	a.problems = append(a.problems, waitProblem{key: key, rule: r, msg: msg})
}

func (a *WaitAPI) decode(v any) {
	m, ok := v.(map[string]any)
	if !ok {
		a.problem("", nil, "is "+valueType(v)+", not a table; until.api is a table with url, wait_status and fail_status")
		return
	}
	for _, k := range sortedKeys(m) {
		x := m[k]
		if slices.Contains(waitAPIKeys, k) {
			a.set = append(a.set, k)
		}
		switch k {
		case "url":
			if s, ok := x.(string); ok {
				a.URL = s
			} else {
				a.problem(k, nil, "is "+valueType(x)+", not a string")
			}
		case "method":
			switch s, ok := x.(string); {
			case !ok:
				a.problem(k, ruleWaitAPIRequest, "is "+valueType(x)+", not a string; use one of "+strings.Join(Methods, ", "))
			case s != "" && !slices.Contains(Methods, s):
				a.problem(k, ruleWaitAPIRequest, ruleMethod.Msg(s, strings.Join(Methods, ", ")))
			default:
				a.Method = s
			}
		case "headers":
			a.decodeHeaders(x)
		case "body":
			a.Body = x
		case "poll":
			s, ok := x.(string)
			d, isDuration := parseDuration(s)
			switch {
			case !ok:
				a.problem(k, ruleWaitAPIPoll, "is "+valueType(x)+", not a duration such as \"30s\"")
			case !isDuration:
				a.problem(k, ruleWaitAPIPoll, fmt.Sprintf("%q is not a duration such as \"30s\"", s))
			case d < MinPoll:
				a.problem(k, ruleWaitAPIPoll, fmt.Sprintf("%q is under 1s", s))
			default:
				a.Poll = s
			}
		case "wait_status":
			a.WaitStatus = a.statuses(k, x)
		case "fail_status":
			a.FailStatus = a.statuses(k, x)
		case "max_unanswered":
			switch n, ok := wholeNumber(x); {
			case !ok:
				a.problem(k, ruleWaitAPIUnanswered, "is "+valueType(x)+", not a whole number")
			case n < 1:
				a.problem(k, ruleWaitAPIUnanswered, fmt.Sprintf("is %d; it is at least 1", n))
			default:
				a.MaxUnanswered = int(n)
			}
		case "done":
			a.Done = a.decodeTest(k, x)
		case "fail":
			a.Fail = a.decodeTest(k, x)
		default:
			a.problem(tmpl.QuoteName(k), nil, fmt.Sprintf("%q is not a field of until.api; use %s", k, joinOr(waitAPIKeys)))
		}
	}
	for _, n := range a.WaitStatus {
		if slices.Contains(a.FailStatus, n) {
			a.problem("fail_status", ruleWaitAPIStatus, fmt.Sprintf("names %d, which wait_status names too; a status means not yet or a failure, not both", n))
		}
	}
}

func (a *WaitAPI) decodeHeaders(x any) {
	m, ok := x.(map[string]any)
	if !ok {
		a.problem("headers", ruleWaitAPIRequest, "is "+valueType(x)+", not a table of header names to values")
		return
	}
	a.Headers = map[string]string{}
	for _, name := range sortedKeys(m) {
		s, ok := m[name].(string)
		if !ok {
			a.problem("headers."+tmpl.QuoteName(name), ruleWaitAPIRequest, "is "+valueType(m[name])+", not a string")
			continue
		}
		a.Headers[name] = s
	}
}

// statuses decodes wait_status or fail_status: a list, maybe empty, of
// status codes, each named once.
func (a *WaitAPI) statuses(key string, x any) []int {
	list, ok := x.([]any)
	if !ok {
		a.problem(key, ruleWaitAPIStatus, "is "+valueType(x)+", not a list of status codes from 100 to 599")
		return nil
	}
	out := []int{}
	for i, e := range list {
		at := fmt.Sprintf("%s[%d]", key, i)
		switch n, ok := statusCode(e); {
		case !ok:
			a.problem(at, ruleWaitAPIStatus, fmt.Sprintf("is %s; a status code is a whole number from 100 to 599", shownValue(e)))
		case slices.Contains(out, n):
			a.problem(at, ruleWaitAPIStatus, fmt.Sprintf("names %d twice", n))
		default:
			out = append(out, n)
		}
	}
	return out
}

// decodeTest decodes done or fail.
func (a *WaitAPI) decodeTest(key string, x any) *WaitTest {
	m, ok := x.(map[string]any)
	if !ok {
		a.problem(key, ruleWaitAPITest, "is "+valueType(x)+", not a table; a test sets status, json with in, or both")
		return &WaitTest{}
	}
	t := &WaitTest{}
	for _, k := range sortedKeys(m) {
		e := m[k]
		at := key + "." + tmpl.QuoteName(k)
		if slices.Contains(waitTestKeys, k) {
			t.set = append(t.set, k)
		}
		switch k {
		case "status":
			list, ok := e.([]any)
			if !ok {
				a.problem(at, ruleWaitAPITestStatus, "is "+valueType(e)+", not a list of status codes from 100 to 599")
				continue
			}
			if len(list) == 0 {
				a.problem(at, ruleWaitAPITestStatus, "is empty; list the status codes the test holds for")
			}
			t.Status = []int{}
			for i, s := range list {
				n, ok := statusCode(s)
				if !ok {
					a.problem(fmt.Sprintf("%s[%d]", at, i), ruleWaitAPITestStatus, fmt.Sprintf("is %s; a status code is a whole number from 100 to 599", shownValue(s)))
					continue
				}
				t.Status = append(t.Status, n)
			}
		case "json":
			switch s, ok := e.(string); {
			case !ok:
				a.problem(at, ruleWaitAPITestJSON, "is "+valueType(e)+", not a path such as \"build.state\"")
			case strings.TrimSpace(s) == "":
				a.problem(at, ruleWaitAPITestJSON, "is blank; it is the path of a value in the answer's JSON, such as \"build.state\"")
			default:
				t.JSON = s
			}
		case "in":
			list, ok := e.([]any)
			if !ok {
				a.problem(at, ruleWaitAPITestJSON, "is "+valueType(e)+", not a list of strings, numbers or booleans")
				continue
			}
			if len(list) == 0 {
				a.problem(at, ruleWaitAPITestJSON, "is empty; list the values the test holds for")
			}
			t.In = []any{}
			for i, v := range list {
				switch v.(type) {
				case string, bool, int64, float64:
					t.In = append(t.In, v)
				default:
					a.problem(fmt.Sprintf("%s[%d]", at, i), ruleWaitAPITestJSON, "is "+valueType(v)+"; in holds strings, numbers or booleans")
				}
			}
		default:
			a.problem(at, ruleWaitAPITest, fmt.Sprintf("%q is not a field of a test; use %s", k, joinOr(waitTestKeys)))
		}
	}
	hasJSON, hasIn := slices.Contains(t.set, "json"), slices.Contains(t.set, "in")
	if !slices.Contains(t.set, "status") && !hasJSON {
		a.problem(key, ruleWaitAPITest, "sets neither status nor json; a test sets status, json with in, or both")
	}
	switch {
	case hasJSON && !hasIn:
		a.problem(key+".in", ruleWaitAPITestJSON, "is required with json: list the values the test holds for")
	case hasIn && !hasJSON:
		a.problem(key+".json", ruleWaitAPITestJSON, "is required with in: the path of the value in the answer's JSON")
	}
	return t
}

// statusCode is v as an HTTP status code, a whole number from 100 to 599.
func statusCode(v any) (int, bool) {
	n, ok := wholeNumber(v)
	if !ok || n < 100 || n > 599 {
		return 0, false
	}
	return int(n), true
}

// shownValue shows a decoded value in a message: a number as it is, else
// its type.
func shownValue(v any) string {
	switch v.(type) {
	case int64, float64:
		return fmt.Sprint(v)
	}
	return valueType(v)
}

// waitAPI checks until.api at field.
func (v *validator) waitAPI(field string, a *WaitAPI) {
	for _, p := range a.problems {
		at := field
		if p.key != "" {
			at += "." + p.key
		}
		v.add(at, cmp.Or(p.rule, ruleWaitUntilAPI), p.msg)
	}
	notTable := slices.ContainsFunc(a.problems, func(p waitProblem) bool { return p.key == "" })
	if notTable {
		return
	}
	if slices.Contains(a.set, "url") && strings.TrimSpace(a.URL) == "" && !slices.ContainsFunc(a.problems, func(p waitProblem) bool { return p.key == "url" }) {
		v.add(field+".url", ruleWaitUntilAPI, "is blank; it is the address the step asks")
	}
	for _, k := range []string{"url", "wait_status", "fail_status"} {
		if !slices.Contains(a.set, k) {
			v.add(field+"."+k, ruleWaitUntilAPI, "is required"+waitAPINeeds[k])
		}
	}
}

// waitAPINeeds says why each required field of until.api is.
var waitAPINeeds = map[string]string{
	"url":         ": the address the step asks",
	"wait_status": ": the status codes that mean not yet, maybe none, as wait_status = []",
	"fail_status": ": the status codes that fail the step at once, maybe none, as fail_status = []",
}

// waitAPIRefs parses the request fields of until.api, where env may be
// referenced, and records the variables they take, as an api step's.
func (v *validator) waitAPIRefs(sc scope, s *Step, a *WaitAPI) {
	from := len(s.templates)
	a.URLT, a.HeadersT = v.requestTemplates(sc, s.Field+".until.api", a.URL, a.Headers, a.Body)
	s.EnvRefs = envRefs(s.templates[from:])
}
