package tmpl

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// printArgs prints each argument the shell passes on its own line, so a
// test sees how the command parsed.
const printArgs = `printf '<%s>\n'`

func shellArgs(t *testing.T, cmd string, r Resolver) string {
	t.Helper()
	tpl, err := Parse(cmd)
	if err != nil {
		t.Fatal(err)
	}
	line, err := tpl.Shell(r)
	if err != nil {
		t.Fatalf("%q: %v", cmd, err)
	}
	out, err := exec.Command("sh", "-c", line).Output()
	if err != nil {
		t.Fatalf("%q ran as %q: %v", cmd, line, err)
	}
	return string(out)
}

func TestValuesNeverMoveTheFlag(t *testing.T) {
	r := mapResolver{
		"inputs.a":    "x -y",
		"inputs.q":    `it's "quoted" -- --z`,
		"inputs.dash": "--label",
		"each.list":   []any{"a", "b c", "-d", "it's"},
	}
	tests := []struct{ cmd, want string }{
		{printArgs + " {{ inputs.a }} {{ each.list }}", "<x -y>\n<a>\n<b c>\n<-d>\n<it's>\n"},
		{printArgs + " {{ inputs.q }} {{ each.list }}", "<it's \"quoted\" -- --z>\n<a>\n<b c>\n<-d>\n<it's>\n"},
		{printArgs + " {{ inputs.dash }} {{ each.list }}", "<--label>\n<a>\n<b c>\n<-d>\n<it's>\n"},
		{printArgs + " {{ inputs.a }} -l {{ each.list }}", "<x -y>\n<-l>\n<a>\n<-l>\n<b c>\n<-l>\n<-d>\n<-l>\n<it's>\n"},
		{printArgs + " 'x -y' {{ each.list }}", "<x -y>\n<a>\n<b c>\n<-d>\n<it's>\n"},
		{printArgs + ` "-q -r" {{ each.list }}`, "<-q -r>\n<a>\n<b c>\n<-d>\n<it's>\n"},
		{printArgs + " x\\ -y {{ each.list }}", "<x -y>\n<a>\n<b c>\n<-d>\n<it's>\n"},
		{printArgs + " --x={{ inputs.q }} {{ inputs.a }}", "<--x=it's \"quoted\" -- --z>\n<x -y>\n"},
		{printArgs + " {{ inputs.a }}/sub", "<x -y/sub>\n"},
	}
	for _, tt := range tests {
		if got := shellArgs(t, tt.cmd, r); got != tt.want {
			t.Errorf("%q printed\n%s\nwant\n%s", tt.cmd, got, tt.want)
		}
	}
}

// acceptedForms are the places CheckShell lets a reference sit.
var acceptedForms = []string{
	"echo {{ inputs.x }}",
	"echo --title={{ inputs.x }} {{ inputs.x }}/a pre-{{ inputs.x }}",
	"echo 'a' {{ inputs.x }} \"b\"",
	"echo {{ inputs.x }}; echo {{ inputs.x }}|cat",
	"cat <<< {{ inputs.x }}",
	`echo \\{{ inputs.x }}`,
	"echo \"$HOME\" {{ inputs.x }} $HOME",
	"X={{ inputs.x }}; echo \"$X\"",
	"(echo {{ inputs.x }})",
	"{ echo {{ inputs.x }}; }",
	"[ {{ inputs.x }} = a ] || echo {{ inputs.x }}",
	"echo $(true) \"$(true)\"",
	printArgs + " -l {{ inputs.x }}",
	"sh -c 'echo \"$(true)\"' {{ inputs.x }}",
	"echo a#b {{ inputs.x }} a#'b'",
	"echo '#' \"#\" \\# {{ inputs.x }}",
	"echo {{ inputs.x }}#a",
	"echo {{ inputs.x }} # it's",
}

func TestCheckShell(t *testing.T) {
	tests := []struct{ cmd, err string }{
		{cmd: "echo '{{ inputs.x }}'", err: "inside quotes"},
		{cmd: `echo "{{ inputs.x }}"`, err: "inside quotes"},
		{cmd: `echo "a {{ inputs.x }} b"`, err: "inside quotes"},
		{cmd: `echo 'it''s {{ inputs.x }}'`, err: "inside quotes"},
		{cmd: "echo x'{{ inputs.x }}'", err: "inside quotes"},
		{cmd: "cat <<EOF\n{{ inputs.x }}\nEOF", err: "here-document"},
		{cmd: `echo \{{ inputs.x }}`, err: "backslash"},
		{cmd: "echo ${{ inputs.x }}", err: "follows a $"},
		{cmd: `echo "$(echo "{{ inputs.x }}")"`, err: "quotes afresh"},
		{cmd: `echo "$(echo {{ inputs.x }})"`, err: "quotes afresh"},
		{cmd: `echo $(echo {{ inputs.x }})`, err: "quotes afresh"},
		{cmd: `echo "$(echo "$(echo "{{ inputs.x }}")")"`, err: "quotes afresh"},
		{cmd: `echo "$(echo "a") {{ inputs.x }}"`, err: "quotes afresh"},
		{cmd: `echo "$(true)" {{ inputs.x }}`, err: "quotes afresh"},
		{cmd: "echo `{{ inputs.x }}`", err: "quotes afresh"},
		{cmd: "echo \"`echo \"{{ inputs.x }}\"`\"", err: "quotes afresh"},
		{cmd: "echo \"`echo \\`echo {{ inputs.x }}\\``\"", err: "quotes afresh"},
		{cmd: "echo `true` {{ inputs.x }}", err: "quotes afresh"},
		{cmd: "echo $(( {{ inputs.x }} ))", err: "quotes afresh"},
		{cmd: `echo "$(( {{ inputs.x }} ))"`, err: "quotes afresh"},
		{cmd: "(( {{ inputs.x }} ))", err: "quotes afresh"},
		{cmd: "(({{ inputs.x }}))", err: "quotes afresh"},
		{cmd: "echo $[ {{ inputs.x }} ]", err: "quotes afresh"},
		{cmd: "echo ${X:-{{ inputs.x }}}", err: "quotes afresh"},
		{cmd: `echo "${X:-{{ inputs.x }}}"`, err: "quotes afresh"},
		{cmd: `echo "${X:-"{{ inputs.x }}"}"`, err: "quotes afresh"},
		{cmd: `echo ${X} {{ inputs.x }}`, err: "quotes afresh"},
		{cmd: `echo $'\'' {{ inputs.x }}`, err: "quotes afresh"},
		{cmd: `echo $"a" {{ inputs.x }}`, err: "quotes afresh"},
		{cmd: "# don't\necho '{{ inputs.x }}'", err: "# comment"},
		{cmd: "# don't\necho {{ inputs.x }}", err: "# comment"},
		{cmd: "# say \"hi\necho \"{{ inputs.x }}\"", err: "# comment"},
		{cmd: "true # it's\necho '{{ inputs.x }}'", err: "# comment"},
		{cmd: "true;# it's\necho {{ inputs.x }}", err: "# comment"},
		{cmd: "echo # {{ inputs.x }}", err: "# comment"},
		{cmd: "echo a \\\n#x'\necho '\n{{ inputs.x }}\necho '", err: "backslash-newline"},
		{cmd: "echo $\\\n(echo {{ inputs.x }})", err: "backslash-newline"},
		{cmd: "echo \"a \\\n\" {{ inputs.x }}", err: "backslash-newline"},
		{cmd: "echo a \\\n {{ inputs.x }}", err: "backslash-newline"},
	}
	for _, cmd := range acceptedForms {
		tests = append(tests, struct{ cmd, err string }{cmd: cmd})
	}
	for _, tt := range tests {
		tpl, err := Parse(tt.cmd)
		if err != nil {
			t.Fatal(err)
		}
		err = tpl.CheckShell()
		switch {
		case tt.err == "" && err != nil:
			t.Errorf("%q: %v", tt.cmd, err)
		case tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)):
			t.Errorf("%q: error %v, want %q", tt.cmd, err, tt.err)
		}
	}
}

func TestAcceptedFormsNeverRunAValue(t *testing.T) {
	shells := []string{"sh"}
	if _, err := exec.LookPath("bash"); err == nil {
		shells = append(shells, "bash")
	}
	dir := t.TempDir()
	evil := "$(touch " + dir + "/pwn)'\"; touch " + dir + "/pwn2"
	values := []any{evil, []any{evil, "-l", evil}}
	for _, form := range acceptedForms {
		tpl, err := Parse(form)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range values {
			line, err := tpl.Shell(mapResolver{"inputs.x": v})
			if err != nil {
				if _, isList := v.([]any); isList {
					continue
				}
				t.Fatalf("%q: %v", form, err)
			}
			for _, sh := range shells {
				cmd := exec.Command(sh, "-c", line)
				cmd.Dir = dir
				_ = cmd.Run()
				for _, f := range []string{"pwn", "pwn2"} {
					if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
						t.Errorf("%s ran %q as %q and it created %s", sh, form, line, f)
						os.Remove(filepath.Join(dir, f))
					}
				}
			}
		}
	}
}
