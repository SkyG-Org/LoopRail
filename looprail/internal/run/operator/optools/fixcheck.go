package optools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// envReference is a {{ env.NAME }} reference, which a fix step's text does
// not fill in.
var envReference = regexp.MustCompile(`\{\{-?\s*env\.`)

// parseWait is how long checking a script's syntax may take.
const parseWait = 5 * time.Second

// fixProposal is in as the proposal to save, once it is checked: a shell
// step with run or script and no brief, an agent step with a brief and no
// commands, a description, and no {{ env. }} reference. A script must parse
// as sh, which runs a shell step's commands.
func fixProposal(ctx context.Context, in fixStepIn) (operator.Proposal, error) {
	p := operator.Proposal{Kind: operator.ProposalKind(strings.TrimSpace(in.Kind)), Description: strings.TrimSpace(in.Description),
		Commands: in.Run, Script: strings.TrimSpace(in.Script), Verify: in.Verify, Brief: strings.TrimSpace(in.Brief),
		Reverts: strings.TrimSpace(in.Reverts), Checked: textLines(in.Checked)}
	if p.Description == "" {
		return p, errors.New("description is empty: say in a sentence what the fix step does")
	}
	switch p.Kind {
	case operator.ProposalShell:
		if err := checkShell(p); err != nil {
			return p, err
		}
	case operator.ProposalAgent:
		if len(p.Commands) > 0 || p.Script != "" || len(p.Verify) > 0 {
			return p, errors.New("an agent fix step runs no commands: drop run, script and verify, and put the checks the agent runs in its brief")
		}
		if p.Brief == "" {
			return p, errors.New("an agent fix step needs a brief: say what the agent changes and how it checks the fix worked")
		}
		if envReference.MatchString(p.Brief) {
			return p, errors.New("brief holds {{ env.NAME }}, which a fix step does not fill in: write ${NAME}")
		}
	default:
		return p, fmt.Errorf("kind is shell or agent, not %q", in.Kind)
	}
	if p.Kind == operator.ProposalShell && p.Script != "" {
		if err := parses(ctx, p.Script); err != nil {
			return p, err
		}
	}
	return p, nil
}

// checkShell checks a shell fix step's commands, script and verify.
func checkShell(p operator.Proposal) error {
	if p.Brief != "" {
		return errors.New("a shell fix step has no brief: drop brief, or make it kind agent")
	}
	switch {
	case len(p.Commands) > 0 && p.Script != "":
		return errors.New("give run or script, not both")
	case len(p.Commands) == 0 && p.Script == "":
		return errors.New("a shell fix step needs run, its exact commands one per entry, or script, a multi-line sh script")
	}
	if err := checkLines("run", p.Commands); err != nil {
		return err
	}
	if err := checkLines("verify", p.Verify); err != nil {
		return err
	}
	if envReference.MatchString(p.Script) {
		return errors.New("script holds {{ env.NAME }}, which a fix step does not fill in: write ${NAME}")
	}
	return nil
}

// checkLines checks each command of field: one line, not empty, with no
// {{ env. }} reference.
func checkLines(field string, commands []string) error {
	for i, c := range commands {
		switch {
		case strings.TrimSpace(c) == "":
			return fmt.Errorf("%s[%d] is empty: drop it", field, i)
		case strings.Contains(strings.TrimSpace(c), "\n"):
			return fmt.Errorf("%s[%d] holds several lines: give each command an entry of its own, or the whole as script", field, i)
		case envReference.MatchString(c):
			return fmt.Errorf("%s[%d] holds {{ env.NAME }}, which a fix step does not fill in: write ${NAME}", field, i)
		}
	}
	return nil
}

// parses checks that script parses as sh, which reads it and runs none of
// it. With no sh to ask, the script is taken as it is.
func parses(ctx context.Context, script string) error {
	sh, err := exec.LookPath("sh")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, parseWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, sh, "-n")
	cmd.Stdin = strings.NewReader(script + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		why := strings.TrimSpace(stderr.String())
		if why == "" {
			why = err.Error()
		}
		return fmt.Errorf("script does not parse as sh: %s", why)
	}
	return nil
}

// textLines is lines trimmed, the empty ones dropped: text only, checked
// for nothing.
func textLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
