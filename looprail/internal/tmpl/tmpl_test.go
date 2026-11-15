package tmpl

import (
	"os/exec"
	"strings"
	"testing"
)

type mapResolver map[string]any

func (m mapResolver) Resolve(r Ref) (any, bool, error) {
	v, ok := m[r.String()]
	return v, ok, nil
}

var values = mapResolver{
	"inputs.title":             "fix it",
	"inputs.evil":              "'; rm -rf / ; echo '",
	"inputs.issue":             int64(1234),
	"inputs.ratio":             0.5,
	"inputs.flag":              true,
	"each.labels":              []any{"bug", "it's urgent"},
	"each.none":                []any{},
	`steps."needs work".loops`: int64(2),
	"steps.review.accepted":    false,
	"steps.file.status":        "passed",
	"each.disposition":         "backlog",
	"steps.x.outputs.obj":      map[string]any{"a": int64(1)},
}

func TestShell(t *testing.T) {
	tests := []struct {
		in, want, err string
	}{
		{in: "echo {{ inputs.title }}", want: "echo 'fix it'"},
		{in: "echo {{inputs.issue}}", want: "echo '1234'"},
		{in: "echo {{ inputs.ratio }} {{ inputs.flag }}", want: "echo '0.5' 'true'"},
		{in: "mkdir -p {{ inputs.title }}/x", want: "mkdir -p 'fix it'/x"},
		{in: "echo {{ inputs.evil }}", want: `echo ''\''; rm -rf / ; echo '\'''`},
		{in: "gh issue create --label {{ each.labels }} --title x", want: `gh issue create --label 'bug' --label 'it'\''s urgent' --title x`},
		{in: "gh issue create --label {{ each.labels }}", want: `gh issue create --label 'bug' --label 'it'\''s urgent'`},
		{in: "gh issue create --label {{ each.none }} --title x", want: "gh issue create  --title x"},
		{in: "echo {{ each.labels }}", want: `echo 'bug' 'it'\''s urgent'`},
		{in: "{{ each.labels }}", want: `'bug' 'it'\''s urgent'`},
		{in: `echo {{ steps."needs work".loops }}`, want: "echo '2'"},
		{in: "echo {{ inputs.title }} {{ each.labels }}", want: `echo 'fix it' 'bug' 'it'\''s urgent'`},
		{in: "echo --x={{ each.labels }}", err: "stand alone"},
		{in: "echo {{ each.labels }}x", err: "stand alone"},
		{in: "echo {{ inputs.missing }}", err: "inputs.missing has no value"},
		{in: "echo {{ steps.x.outputs.obj }}", err: "not a single value"},
	}
	for _, tt := range tests {
		tpl, err := Parse(tt.in)
		if err != nil {
			t.Fatalf("%q: %v", tt.in, err)
		}
		got, err := tpl.Shell(values)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%q: error %v, want %q", tt.in, err, tt.err)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%q = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
}

func TestShellQuotingSurvivesTheShell(t *testing.T) {
	for _, v := range []string{"'; rm -rf / ; echo '", "$(touch /tmp/pwned)", "`id`", "a\nb", `"\'`, "--help", "*"} {
		tpl, _ := Parse("printf %s {{ inputs.v }}")
		cmd, err := tpl.Shell(mapResolver{"inputs.v": v})
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("sh", "-c", cmd).Output()
		if err != nil || string(out) != v {
			t.Errorf("%q came back as %q (%v)", v, out, err)
		}
	}
}

func TestPlain(t *testing.T) {
	tpl, err := Parse("Issue {{ inputs.issue }}: {{ inputs.evil }} {{ each.labels }} {{ steps.x.outputs.obj }}")
	if err != nil {
		t.Fatal(err)
	}
	got, err := tpl.Plain(values)
	want := `Issue 1234: '; rm -rf / ; echo ' ["bug","it's urgent"] {"a":1}`
	if err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{"{{ inputs.x", "{{ a == b }}", "{{ }}", "{{ inputs. }}", `{{ steps."x }}`} {
		if _, err := Parse(in); err == nil {
			t.Errorf("%q parsed", in)
		}
	}
}

func TestSingle(t *testing.T) {
	tests := map[string]bool{
		"{{ steps.a.outputs }}":       true,
		" {{ steps.a.outputs }} ":     true,
		"x{{ steps.a.outputs }}":      false,
		"{{ a }}{{ b }}":              false,
		"plain":                       false,
		"{{ steps.\"a b\".outputs }}": true,
	}
	for in, want := range tests {
		tpl, err := Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tpl.Single(); ok != want {
			t.Errorf("%q single = %v", in, ok)
		}
	}
}

func TestWhen(t *testing.T) {
	tests := []struct {
		in   string
		want bool
		err  string
	}{
		{in: "{{ each.disposition == 'backlog' }}", want: true},
		{in: `{{ each.disposition == "fix_now" }}`, want: false},
		{in: "{{ each.disposition != 'fix_now' }}", want: true},
		{in: `{{ steps."needs work".loops == 2 && steps.review.accepted == false }}`, want: true},
		{in: `{{ steps."needs work".loops == 2.0 }}`, want: true},
		{in: "{{ steps.review.accepted || inputs.flag }}", want: true},
		{in: "{{ !steps.review.accepted }}", want: true},
		{in: "{{ !(steps.review.accepted || inputs.flag) }}", want: false},
		{in: "{{ inputs.flag && !inputs.flag || true }}", want: true},
		{in: "{{ inputs.flag && (!inputs.flag || false) }}", want: false},
		{in: "{{ inputs.issue == 1234 }}", want: true},
		{in: "{{ inputs.issue == '1234' }}", want: false},
		{in: "{{ inputs.issue == -1 }}", want: false},
		{in: "{{ steps.gone.outputs.x == 'a' }}", want: false},
		{in: "{{ steps.gone.outputs.x != 'a' }}", want: true},
		{in: "{{ steps.file.status == 'passed' }}", want: true},
		{in: "{{ inputs.title }}", err: "not true or false"},
		{in: "{{ !inputs.title }}", err: "! needs true or false"},
		{in: "{{ steps.gone.status && true }}", err: "&& needs"},
		{in: "inputs.flag", err: "one {{ }}"},
		{in: "{{ a }} {{ b }}", err: "one {{ }}"},
		{in: "{{ (inputs.flag }}", err: "missing )"},
		{in: "{{ inputs.flag == }}", err: "ends early"},
		{in: "{{ inputs.flag inputs.flag }}", err: "unexpected"},
	}
	for _, tt := range tests {
		e, err := ParseWhen(tt.in)
		var got bool
		if err == nil {
			got, err = Eval(e, values)
		}
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%q: error %v, want %q", tt.in, err, tt.err)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%q = %v, %v; want %v", tt.in, got, err, tt.want)
		}
	}
}
