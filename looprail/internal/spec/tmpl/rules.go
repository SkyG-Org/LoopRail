package tmpl

import "github.com/SkyG-Org/LoopRail/looprail/internal/spec/rules"

var (
	ruleUnclosed   = rules.New(rules.Templates, "template-unclosed", "A `{{` has no closing `}}`.", "{{ at position %d has no closing }}")
	ruleExpression = rules.New(rules.Templates, "template-expression", "A `{{ }}` outside `when` holds an expression, not one reference.", "{{%s}} must hold one reference, not an expression")
	ruleWhenForm   = rules.New(rules.When, "when-form", "`when` is not exactly one `{{ }}`.", "must be one {{ }} expression, such as {{ steps.review.accepted == false }}")
	ruleUnexpected = rules.New(rules.Templates, "expr-unexpected", "A `{{ }}` holds a character that cannot start or continue a reference or an expression.", "unexpected %q at position %d")
	ruleEndsEarly  = rules.New(rules.Templates, "expr-ends-early", "A `{{ }}` ends where a value should come, as after `==` or `&&`, or is empty.", "expression ends early")
	ruleParen      = rules.New(rules.When, "expr-paren", "A `(` in `when` has no closing `)`.", "missing ) at position %d")
	ruleString     = rules.New(rules.Templates, "expr-string", "A quoted string or quoted name has no closing quote.", "unterminated string at position %d")
	ruleNumber     = rules.New(rules.When, "expr-number", "A number in `when` does not parse.", "bad number %q")
	ruleName       = rules.New(rules.Templates, "expr-name", "A `.` in a reference is not followed by a name.", "missing name after . at position %d")

	ruleShellNested    = rules.New(rules.Shell, "shell-nested", "A reference in a shell command comes after `$(`, a backtick, `${`, `$((`, `((`, `$[`, `$'` or `$\"`.", `comes after a $(, ${, $((, backtick or similar, inside which the shell quotes afresh; set a variable first, as in X={{ inputs.title }}; echo "$(f "$X")"`)
	ruleShellContinued = rules.New(rules.Shell, "shell-continued", "A reference in a shell command comes after a backslash-newline.", "comes after a backslash-newline, which the shell deletes before reading the command; keep the command on one line, or split it into two commands")
	ruleShellComment   = rules.New(rules.Shell, "shell-comment", "A reference in a shell command comes after a `#` comment.", "comes after a # comment, inside which the shell ignores quotes; put comments after the last reference, or drop them")
	ruleShellQuotes    = rules.New(rules.Shell, "shell-in-quotes", "A reference in a shell command sits inside the command's own quotes.", "is inside quotes; a reference is quoted for you, so write it bare, as in echo {{ inputs.title }}")
	ruleShellHeredoc   = rules.New(rules.Shell, "shell-heredoc", "A reference in a shell command sits in a here-document.", "is inside a here-document, where quoting does not apply")
	ruleShellBackslash = rules.New(rules.Shell, "shell-backslash", "A reference in a shell command comes right after a `\\`.", "follows a backslash, which would undo its quoting")
	ruleShellDollar    = rules.New(rules.Shell, "shell-dollar", "A reference in a shell command comes right after a `$`.", "follows a $, which would change its quoting")
)
