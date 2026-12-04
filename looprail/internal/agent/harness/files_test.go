package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

func TestReadTextFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	num := func(n int) *int { return &n }
	for _, c := range []struct {
		name        string
		path        string
		line, limit *int
		want        string
		wantErr     string
	}{
		{name: "relative path", path: "f.txt", wantErr: "path must be absolute: f.txt"},
		{name: "missing file", path: filepath.Join(dir, "gone.txt"), wantErr: "no such file"},
		{name: "whole file", path: path, want: "one\ntwo\nthree\nfour\n"},
		{name: "line", path: path, line: num(3), want: "three\nfour\n"},
		{name: "line one is the start", path: path, line: num(1), want: "one\ntwo\nthree\nfour\n"},
		{name: "limit", path: path, limit: num(2), want: "one\ntwo\n"},
		{name: "line and limit", path: path, line: num(2), limit: num(2), want: "two\nthree\n"},
		{name: "line past the end", path: path, line: num(99), want: ""},
		{name: "limit past the end", path: path, limit: num(99), want: "one\ntwo\nthree\nfour\n"},
		{name: "line and limit past the end", path: path, line: num(4), limit: num(99), want: "four\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := (&client{}).ReadTextFile(context.Background(), acp.ReadTextFileRequest{Path: c.path, Line: c.line, Limit: c.limit})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err %v, want one with %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Content != c.want {
				t.Errorf("content %q, want %q", got.Content, c.want)
			}
		})
	}
}

func TestWriteTextFile(t *testing.T) {
	deep := filepath.Join("a", "b", "f.txt")
	writeDeep := func(t *testing.T, dir string) {
		t.Helper()
		path := filepath.Join(dir, deep)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("hello\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name     string
		client   *client
		setup    func(t *testing.T, dir string)
		path     string
		relative bool
		content  string
		wantErr  string
		wantPerm bool
		wantFile bool
		notMade  string
	}{
		{name: "relative path", client: &client{}, path: "f.txt", relative: true, wantErr: "path must be absolute: f.txt"},
		{name: "creates the folders and the file", client: &client{}, path: deep, content: "hello\n", wantFile: true},
		{name: "overwrites", client: &client{}, setup: writeDeep, path: deep, content: "again\n", wantFile: true},
		{name: "a folder in the way", client: &client{}, setup: writeDeep, path: filepath.Join(deep, "g.txt"), wantErr: "not a directory"},
		{name: "read-only", client: &client{readOnly: true}, path: filepath.Join("ro", "f.txt"), content: "no", wantErr: filepath.Join("ro", "f.txt"), wantPerm: true, notMade: "ro"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.setup != nil {
				c.setup(t, dir)
			}
			path := c.path
			if !c.relative {
				path = filepath.Join(dir, c.path)
			}
			_, err := c.client.WriteTextFile(context.Background(), acp.WriteTextFileRequest{Path: path, Content: c.content})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err %v, want one with %q", err, c.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			var perr *PermissionError
			if errors.As(err, &perr) != c.wantPerm {
				t.Errorf("permission error %v, want %v", perr, c.wantPerm)
			}
			if c.wantFile {
				b, err := os.ReadFile(path)
				if err != nil || string(b) != c.content {
					t.Errorf("file %q, err %v, want %q", b, err, c.content)
				}
			}
			if c.notMade != "" {
				if _, err := os.Stat(filepath.Join(dir, c.notMade)); !os.IsNotExist(err) {
					t.Errorf("the write made %s: %v", c.notMade, err)
				}
			}
		})
	}
}

// A read-only write is an error for the agent and a refused call of the
// turn, which ends only once the agent asked for more than it may.
func TestAReadOnlyWriteIsARefusedCall(t *testing.T) {
	for _, commands := range []bool{false, true} {
		var failed error
		c := &client{readOnly: true, commands: commands, refuse: func(err error) { failed = err }}
		path := filepath.Join(t.TempDir(), "f.txt")
		for i := range gateRefusals + 1 {
			_, err := c.WriteTextFile(context.Background(), acp.WriteTextFileRequest{Path: path, Content: "x"})
			var perr *PermissionError
			if !errors.As(err, &perr) {
				t.Fatalf("commands %v: err %v", commands, err)
			}
			if wantFailed := i == gateRefusals; (failed != nil) != wantFailed {
				t.Fatalf("commands %v: after %d writes the session was told %v", commands, i+1, failed)
			}
		}
		var perr *PermissionError
		if !errors.As(failed, &perr) || len(perr.Calls) != gateRefusals+1 {
			t.Errorf("commands %v: the session was told %v", commands, failed)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("commands %v: the file exists: %v", commands, err)
		}
	}
}
