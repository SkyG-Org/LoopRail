// Package notify is the notifier of a run: it turns the run's --std events
// into notifications, when a run needs a person, fails or ends, and hands
// them to sinks: the freedesktop notification server on Linux, and the
// person's notify command, which reads each as JSON on stdin. It runs in
// the runner, the one writer of a run's events. It imports protocol/events
// and nothing under run/. It holds the notifier's settings, the classifier
// of the events and the rate-limited dispatcher. The guide's Notifications
// page, site/mds/notifications.md, says what a person sees.
//
// Notifications are off in a Go test binary, the runners it starts included,
// so no test reaches the desktop or runs a notify command it did not give. A
// test that checks what a run notifies sets LOOPRAIL_NOTIFY_TEST_SINK
// (EnvTestSink) to a file, which the runner appends each notification to as
// a JSON line, as internal/cli/notify_test.go does.
package notify

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The groups of events. A list names a group to name all its keys.
const (
	GroupNeedsInput = "needs-input"
	GroupError      = "error"
	GroupDone       = "done"
	// groupInfo holds the keys no group name selects.
	groupInfo = "info"
)

// The list words that are not a key or a group.
const (
	listDefault = "default"
	listAll     = "all"
)

type keyInfo struct {
	key   string
	group string
	on    bool
}

// keys is every event key, in the order status lists them.
var keys = []keyInfo{
	{"question.human", GroupNeedsInput, true},
	{"question.failure", GroupNeedsInput, true},
	{"question.agent", GroupNeedsInput, true},
	{"question.revised", GroupNeedsInput, false},
	{"question.operator-queue", GroupNeedsInput, false},
	{"question.operator-command", GroupNeedsInput, true},
	{"migrate", GroupNeedsInput, false},
	{"confirm", GroupNeedsInput, false},
	{"inputs", GroupNeedsInput, false},
	{"checkpoint", GroupNeedsInput, false},
	{"proceed", GroupNeedsInput, false},
	{"authorize", GroupNeedsInput, true},

	{"step.failed", GroupError, true},
	{"step.limited", GroupError, true},
	{"step.rejected", GroupError, false},
	{"step.item-failed", GroupError, false},
	{"error.older-spec", GroupError, true},
	{"error.reply", GroupError, false},
	{"done.invalid", GroupError, false},
	{"operator.failed", GroupError, true},
	{"operator.gave-up", GroupError, false},
	{"operator.proposal", GroupError, false},
	{"step.session-replaced", GroupError, false},

	{"done.passed", GroupDone, true},
	{"done.failed", GroupDone, true},
	{"done.cancelled", GroupDone, true},
	{"done.interrupted", GroupDone, true},
	{"step.passed", GroupDone, false},
	{"step.retry", GroupDone, false},

	{"run.paused", groupInfo, false},
	{"run.started", groupInfo, false},
	{"migrated", groupInfo, false},
	{"operator.note", groupInfo, false},
	{"operator.title", groupInfo, false},
	{"operator.investigation", groupInfo, false},
	{"operator.script", groupInfo, false},
	{"operator.reflect", groupInfo, false},
	{"operator.fix", groupInfo, false},
	{"operator.started", groupInfo, false},
	{"operator.replaced", groupInfo, false},
}

// Keys is every event key, in a fixed order.
func Keys() []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k.key
	}
	return out
}

// DefaultEvents is the keys on with nothing configured.
func DefaultEvents() []string {
	var out []string
	for _, k := range keys {
		if k.on {
			out = append(out, k.key)
		}
	}
	return out
}

// groupOf is the group of key, or "" for no key.
func groupOf(key string) string {
	for _, k := range keys {
		if k.key == key {
			return k.group
		}
	}
	return ""
}

// expand is the keys one word of a list names: a key, a group, default or
// all.
func expand(word string) ([]string, bool) {
	switch word {
	case listDefault:
		return DefaultEvents(), true
	case listAll:
		return Keys(), true
	case GroupNeedsInput, GroupError, GroupDone:
		var out []string
		for _, k := range keys {
			if k.group == word {
				out = append(out, k.key)
			}
		}
		return out, true
	}
	if groupOf(word) != "" {
		return []string{word}, true
	}
	return nil, false
}

// ErrUnknownEvent is the error of a list that names no event or group.
var ErrUnknownEvent = errors.New("not a notification event or group")

// ParseList reads a list of event keys and groups, comma-separated, left to
// right from the empty set: a word adds what it names, and -word removes it.
// A list that starts with a -word starts from the default set. It returns
// the keys on, in the order of Keys.
func ParseList(list string) ([]string, error) {
	on := map[string]bool{}
	first := true
	for word := range strings.SplitSeq(list, ",") {
		word = strings.TrimSpace(word)
		if word == "" {
			continue
		}
		name, remove := strings.CutPrefix(word, "-")
		named, ok := expand(name)
		if !ok {
			return nil, fmt.Errorf("%q is %w; the groups are needs-input, error and done, and looprail notify status lists the events", name, ErrUnknownEvent)
		}
		if first && remove {
			for _, k := range DefaultEvents() {
				on[k] = true
			}
		}
		first = false
		for _, k := range named {
			on[k] = !remove
		}
	}
	var out []string
	for _, k := range keys {
		if on[k.key] {
			out = append(out, k.key)
		}
	}
	return out, nil
}

// enabled says whether key is among events.
func enabled(events []string, key string) bool {
	return slices.Contains(events, key)
}
