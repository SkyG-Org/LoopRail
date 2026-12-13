package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// While the run goes, a title the page posts goes to the run as a title
// reply, the run event it sends settles the post and shows the title, and
// a refusal is a conflict that says why.
func TestATitleIsAReplyWhileTheRunGoes(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunRunning})
	if run := a.snapshot(t)["run"].(map[string]any); run["retitle"] != true {
		t.Errorf("a running run's page offers no title: %v", run)
	}
	if p := answer(t, a.post("title", `{}`, nil)); p.code != http.StatusBadRequest {
		t.Errorf("a post with no title: %d %v", p.code, p.body)
	}
	got := a.post("title", `{"title":"Ship the release"}`, nil)
	r := a.reply(t, 1)
	if r["title"] != "Ship the release" || r["id"] == nil {
		t.Errorf("the title reply %v", r)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Title: "Ship the release", TitleBy: events.TitleByPerson})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the title: %d %v", p.code, p.body)
	}
	if run := a.snapshot(t)["run"].(map[string]any); run["title"] != "Ship the release" {
		t.Errorf("the run's title %v", run["title"])
	}

	got = a.post("title", `{"title":""}`, nil)
	r = a.reply(t, 2)
	if r["title"] != "" {
		t.Errorf("an empty title's reply %v", r)
	}
	a.feed(t, events.Error{Event: "error", Error: events.NotWaiting, Message: "the run takes no title now", Reply: r["id"].(string)})
	if p := answer(t, got); p.code != http.StatusConflict || !strings.Contains(fmt.Sprint(p.body["error"]), "takes no title") {
		t.Errorf("a title the run refused: %d %v", p.code, p.body)
	}
}

// Once the run ended, a title goes to the function the command line gave,
// in this process, and the page shows the title in force it returns.
func TestATitleAfterTheEndIsWrittenHere(t *testing.T) {
	a := ended(t, time.Hour, nil)
	if run := a.snapshot(t)["run"].(map[string]any); run["retitle"] != nil {
		t.Errorf("a page with nothing to write a title with offers one: %v", run)
	}
	if p := answer(t, a.post("title", `{"title":"Ship it"}`, nil)); p.code != http.StatusConflict {
		t.Errorf("a title with nothing to write it: %d %v", p.code, p.body)
	}
	var wrote []string
	a.w.SetAfterEnd(AfterEnd{Title: func(_ context.Context, dir, title string) (string, error) {
		if dir != a.dir {
			return "", fmt.Errorf("the folder %s", dir)
		}
		wrote = append(wrote, title)
		if title == "" {
			return "Fix flaky trail test", nil
		}
		return strings.TrimSpace(title), nil
	}})
	page := a.page()
	if run := a.snapshot(t)["run"].(map[string]any); run["retitle"] != true {
		t.Errorf("an ended run's page offers no title: %v", run)
	}
	if p := answer(t, a.post("title", `{"title":" Ship it "}`, nil)); p.code != http.StatusOK {
		t.Errorf("the title: %d %v", p.code, p.body)
	}
	if run := a.snapshot(t)["run"].(map[string]any); run["title"] != "Ship it" || run["state"] != events.RunDone {
		t.Errorf("the ended run %v", run)
	}
	var shown []string
	for _, m := range heard(t, page) {
		if m.Type == "run" {
			shown = append(shown, m.Run.Title)
		}
	}
	if len(shown) == 0 || shown[len(shown)-1] != "Ship it" {
		t.Errorf("the page heard the titles %q", shown)
	}
	if p := answer(t, a.post("title", `{"title":""}`, nil)); p.code != http.StatusOK {
		t.Errorf("an empty title: %d %v", p.code, p.body)
	}
	if run := a.snapshot(t)["run"].(map[string]any); run["title"] != "Fix flaky trail test" {
		t.Errorf("the cleared title %v", run["title"])
	}
	if a.replied() != 0 || len(wrote) != 2 || wrote[1] != "" {
		t.Errorf("replied %d, wrote %q", a.replied(), wrote)
	}
}
