package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// fetch is the body of the page at url, with the status.
func fetch(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := pageClient.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// status --web follows a run that ended on the Simple page, drawn whole on
// the server, with the Expert page beside it, or with web.first_page set
// to expert the other way round, and exits as the run did. --web2, its
// old name, does the same and warns that it is deprecated.
func TestStatusWebServesTheFirstPage(t *testing.T) {
	const simple, expert = `data-part="now"`, `data-el="run-bar"`
	for _, tc := range []struct {
		name, sentence string
		code, want     int
		flag, first    string
	}{
		{"passed", "<b>Finished: passed</b>", 0, 0, "--web", ""},
		{"failed", "<b>Stopped after a failure</b>", 3, 1, "--web", ""},
		{"expert first", "<b>Finished: passed</b>", 0, 0, "--web", "expert"},
		{"web2", "<b>Finished: passed</b>", 0, 0, "--web2", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(userconfig.EnvFirstPage, tc.first)
			wf := writeStatusLooprail(t, tc.code)
			dir := filepath.Join(t.TempDir(), "run")
			var stderr bytes.Buffer
			if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), io.Discard, &stderr); code != tc.want {
				t.Fatalf("run exit %d, want %d: %s", code, tc.want, stderr.String())
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hold, urls, codes := make(chan struct{}), make(chan string, 1), make(chan int, 1)
			var out lockedBuffer
			go func() {
				codes <- statusWith(ctx, []string{tc.flag, dir}, nil, io.Discard, &out, 5*time.Millisecond, webHooks{
					open:    func(string) error { return errors.New("no browser here") },
					serving: func(u string) { urls <- u; <-hold },
				})
			}()
			var url string
			select {
			case url = <-urls:
			case <-time.After(30 * time.Second):
				t.Fatalf("status %s never served the page: %s", tc.flag, out.String())
			}
			first := simple
			if tc.first == "expert" {
				first = expert
			}
			if code, page := fetch(t, url); code != http.StatusOK || !strings.Contains(page, first) {
				t.Errorf("the first page: %d %.600s", code, page)
			}
			if code, page := fetch(t, url+"simple"); code != http.StatusOK || !strings.Contains(page, tc.sentence) || !strings.Contains(page, simple) || !strings.Contains(page, `href="expert#overview~line"`) {
				t.Errorf("the Simple page: %d %.600s", code, page)
			}
			if code, page := fetch(t, url+"expert"); code != http.StatusOK || !strings.Contains(page, expert) || strings.Count(page, `data-el="view-selector"`) != 1 || !strings.Contains(page, `<a href="simple" data-to="simple"`) {
				t.Errorf("the Expert page: %d", code)
			}
			close(hold)
			select {
			case got := <-codes:
				if got != tc.want {
					t.Errorf("exit %d, want %d: %s", got, tc.want, out.String())
				}
			case <-time.After(time.Minute):
				t.Fatalf("status %s did not exit", tc.flag)
			}
			if warned := strings.Contains(out.String(), "--web2 is deprecated: use --web"); warned != (tc.flag == "--web2") {
				t.Errorf("status %s warned %v: %s", tc.flag, warned, out.String())
			}
		})
	}
}

// A web.first_page that is neither simple nor expert, in the environment
// or in the file, stops runs status --web before it serves, naming the two.
func TestWebFirstPageIsSimpleOrExpert(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(userconfig.EnvFirstPage, "fancy")
	wf := writeStatusLooprail(t, 0)
	dir := filepath.Join(t.TempDir(), "run")
	if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), io.Discard, io.Discard); code != 0 {
		t.Fatalf("run exit %d", code)
	}
	var out bytes.Buffer
	if code := statusWith(context.Background(), []string{"--web", dir}, nil, io.Discard, &out, 0, webHooks{}); code != 2 ||
		!strings.Contains(out.String(), "LOOPRAIL_WEB_FIRST_PAGE=fancy: web.first_page: takes simple or expert") {
		t.Errorf("exit %d: %s", code, out.String())
	}
	t.Setenv(userconfig.EnvFirstPage, "")
	if err := os.MkdirAll(filepath.Join(home, ".looprail"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".looprail", "config.toml"), []byte("[web]\nfirst_page = \"fancy\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := statusWith(context.Background(), []string{"--web", dir}, nil, io.Discard, &out, 0, webHooks{}); code != 2 ||
		!strings.Contains(out.String(), "web.first_page: takes simple or expert") {
		t.Errorf("exit %d: %s", code, out.String())
	}
}

// --web2 goes as --web does: with --addr, never with another mode.
func TestWeb2IsAModeFlag(t *testing.T) {
	project := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "--web2", "--detach", "wf.toml"}, "pass one of --web, --tui, --std and --detach, not two"},
		{[]string{"run", "--tui", "--addr", "8080", "wf.toml"}, "--addr goes with --web"},
		{[]string{"status", "--watch", "--web2", "wf-abc"}, "usage"},
		{[]string{"runs", "resume", "--dir", project, "--web2", "--std", "wf-abc"}, "pass one of --web, --tui, --std and --detach, not two"},
		{[]string{"runs", "resume", "--dir", project, "--tui", "--addr", "8080", "wf-abc"}, "--addr goes with --web"},
	} {
		var stderr bytes.Buffer
		if code := Run(context.Background(), c.args, strings.NewReader(""), io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, stderr.String())
		}
	}
}
