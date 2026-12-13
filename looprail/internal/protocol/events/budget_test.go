package events

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// The budgets of a line's texts: they are the cells of the protocol
// reference, so none grows without bound.
const (
	summaryMax = 160
	detailsMax = 6
	detailMax  = 200
	whatMax    = 200
)

// overBudget names each text of m over its budget: a summary that is not
// one sentence of at most summaryMax characters, more than detailsMax
// details, a detail longer than detailMax, or a field's description, those
// every reply carries included, longer than whatMax.
func overBudget(m Message) []string {
	line := m.Direction + " " + m.Name
	var out []string
	if n := utf8.RuneCountInString(m.Summary); n > summaryMax {
		out = append(out, fmt.Sprintf("%s: summary is %d characters, over %d", line, n, summaryMax))
	}
	if !oneSentence(m.Summary) {
		out = append(out, fmt.Sprintf("%s: summary is not one sentence: %q", line, m.Summary))
	}
	if len(m.Details) > detailsMax {
		out = append(out, fmt.Sprintf("%s: %d details, over %d", line, len(m.Details), detailsMax))
	}
	for i, d := range m.Details {
		if n := utf8.RuneCountInString(d); n > detailMax {
			out = append(out, fmt.Sprintf("%s: detail %d is %d characters, over %d", line, i+1, n, detailMax))
		}
		if strings.TrimSpace(d) == "" {
			out = append(out, fmt.Sprintf("%s: detail %d is empty", line, i+1))
		}
	}
	for _, f := range m.Fields {
		if n := utf8.RuneCountInString(f.Description); n > whatMax {
			out = append(out, fmt.Sprintf("%s: field %s is %d characters, over %d", line, f.Name, n, whatMax))
		}
	}
	return out
}

// oneSentence says s is one sentence: it ends in a full stop, and no full
// stop, question mark or exclamation mark ends a sentence before that.
func oneSentence(s string) bool {
	if !strings.HasSuffix(s, ".") {
		return false
	}
	body := strings.TrimSuffix(s, ".")
	return !strings.ContainsAny(body, "?!") && !strings.Contains(body, ". ")
}

func TestEveryTextIsWithinItsBudget(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		for _, e := range overBudget(m) {
			t.Error(e)
		}
	}
}

// A text over its budget is named by its line and its field.
func TestATextOverItsBudgetIsNamed(t *testing.T) {
	long := strings.Repeat("a", 201)
	m := Message{Name: "step", Direction: DirEvent, Summary: "One. Two.",
		Details: []string{"1", "2", "3", "4", "5", long, "7"},
		Fields:  []MessageField{{Name: "files", Description: long}, {Name: "log", Description: "Short."}}}
	got := strings.Join(overBudget(m), "\n")
	for _, want := range []string{"event step: summary is not one sentence", "event step: 7 details, over 6", "event step: detail 6 is 201 characters", "event step: field files is 201 characters"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "field log") {
		t.Errorf("a short field is named:\n%s", got)
	}
	m.Summary = strings.Repeat("a", 160) + "."
	if got := strings.Join(overBudget(m), "\n"); !strings.Contains(got, "event step: summary is 161 characters, over 160") {
		t.Errorf("a long summary is not named:\n%s", got)
	}
}
