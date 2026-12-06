package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// status --web2 follows a run that ended on the simple page, drawn whole
// on the server, with --web's page beside it, and exits as --web does.
func TestStatusWeb2ServesTheSimplePage(t *testing.T) {
	for _, tc := range []struct {
		name, sentence string
		code, want     int
	}{{"passed", "<b>Finished: passed</b>", 0, 0}, {"failed", "<b>Stopped after a failure</b>", 3, 1}} {
		t.Run(tc.name, func(t *testing.T) {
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
				codes <- statusWith(ctx, []string{"--web2", dir}, nil, io.Discard, &out, 5*time.Millisecond, webHooks{
					open:    func(string) error { return errors.New("no browser here") },
					serving: func(u string) { urls <- u; <-hold },
				})
			}()
			var url string
			select {
			case url = <-urls:
			case <-time.After(30 * time.Second):
				t.Fatalf("status --web2 never served the page: %s", out.String())
			}
			code, page := fetch(t, url)
			if code != http.StatusOK || !strings.Contains(page, tc.sentence) || !strings.Contains(page, `data-part="now"`) || !strings.Contains(page, `href="expert"`) {
				t.Errorf("the simple page: %d %.600s", code, page)
			}
			if code, expert := fetch(t, url+"expert"); code != http.StatusOK || !strings.Contains(expert, `data-el="run-bar"`) ||
				strings.Count(expert, `data-el="simple-switch"`) != 1 {
				t.Errorf("the expert page: %d", code)
			}
			close(hold)
			select {
			case got := <-codes:
				if got != tc.want {
					t.Errorf("exit %d, want %d: %s", got, tc.want, out.String())
				}
			case <-time.After(time.Minute):
				t.Fatal("status --web2 did not exit")
			}
		})
	}
}

// --web2 is one of the mode flags, and --addr goes with it.
func TestWeb2IsAModeFlag(t *testing.T) {
	project := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "--web2", "--detach", "wf.toml"}, "pass one of --web, --web2, --tui, --std and --detach, not two"},
		{[]string{"run", "--web2", "--web", "wf.toml"}, "pass one of --web, --web2, --tui, --std and --detach, not two"},
		{[]string{"run", "--tui", "--addr", "8080", "wf.toml"}, "--addr goes with --web or --web2"},
		{[]string{"status", "--web", "--web2", "wf-abc"}, "usage"},
		{[]string{"status", "--watch", "--web2", "wf-abc"}, "usage"},
		{[]string{"runs", "resume", "--dir", project, "--web2", "--std", "wf-abc"}, "pass one of --web, --web2, --tui, --std and --detach, not two"},
		{[]string{"runs", "resume", "--dir", project, "--tui", "--addr", "8080", "wf-abc"}, "--addr goes with --web or --web2"},
	} {
		var stderr bytes.Buffer
		if code := Run(context.Background(), c.args, strings.NewReader(""), io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, stderr.String())
		}
	}
}
