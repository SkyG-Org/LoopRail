package askhuman

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveAttachment(t *testing.T) {
	// The temp folder may sit behind a symlink, which resolveAttachment
	// resolves.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	run := filepath.Join(root, "run")
	write(t, filepath.Join(work, "notes.md"), "# notes")
	write(t, filepath.Join(work, "sub", "data"), "plain text")
	write(t, filepath.Join(run, "out.json"), "{}")
	write(t, filepath.Join(root, "secret.txt"), "secret")
	write(t, filepath.Join(work, "big.txt"), strings.Repeat("x", 101))
	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(work, "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(run, "out.json"), filepath.Join(work, "link.json")); err != nil {
		t.Fatal(err)
	}

	good := []struct {
		path, want, kind string
	}{
		{"notes.md", filepath.Join(work, "notes.md"), "text/markdown"},
		{"sub/../sub/data", filepath.Join(work, "sub", "data"), "text/plain; charset=utf-8"},
		{filepath.Join(run, "out.json"), filepath.Join(run, "out.json"), "application/json"},
		{"link.json", filepath.Join(run, "out.json"), "application/json"},
	}
	for _, c := range good {
		t.Run(c.path, func(t *testing.T) {
			a, err := resolveAttachment(c.path, work, run, 100)
			if err != nil {
				t.Fatal(err)
			}
			if a.Path != c.want || a.Size == 0 || !strings.HasPrefix(a.Type, strings.SplitN(c.kind, ";", 2)[0]) {
				t.Fatalf("resolveAttachment() = %+v, want path %s type %s", a, c.want, c.kind)
			}
		})
	}

	bad := []struct {
		name, path, err string
	}{
		{"dotdot", "../secret.txt", "outside"},
		{"absolute outside", filepath.Join(root, "secret.txt"), "outside"},
		{"symlink out", "leak.txt", "outside"},
		{"directory", "sub", "not a regular file"},
		{"oversized", "big.txt", "more than the 100"},
		{"missing", "gone.txt", "gone.txt"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			_, err := resolveAttachment(c.path, work, run, 100)
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("resolveAttachment(%q) = %v, want an error containing %q", c.path, err, c.err)
			}
		})
	}
}

func TestStoreUpload(t *testing.T) {
	run := t.TempDir()
	dir := filepath.Join(run, "questions", "q1")
	cases := []struct {
		name, want string
	}{
		{"../../x", "x"},
		{".env", "env"},
		{`a/b\c.txt`, "c.txt"},
		{"c.txt", "c-1.txt"},
		{"..", "upload"},
		// The last 200 bytes start with a dot, which is trimmed after the cut.
		{strings.Repeat("a", 50) + "." + strings.Repeat("b", 199), strings.Repeat("b", 199)},
		// The last 200 bytes are all dots, so safeName gives "upload", which
		// ".." already took.
		{"a" + strings.Repeat(".", 200), "upload-1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path, err := storeUpload(run, "q1", c.name, strings.NewReader("data"), 10)
			if err != nil {
				t.Fatal(err)
			}
			if path != filepath.Join(dir, c.want) {
				t.Fatalf("stored at %s, want %s", path, filepath.Join(dir, c.want))
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != "data" {
				t.Fatalf("stored %q, %v", b, err)
			}
		})
	}

	t.Run("over the cap", func(t *testing.T) {
		_, err := storeUpload(run, "q1", "big.bin", bytes.NewReader(make([]byte, 11)), 10)
		if err == nil || !strings.Contains(err.Error(), "more than the 10") {
			t.Fatalf("storeUpload() = %v, want the cap refused", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "big.bin")); !os.IsNotExist(err) {
			t.Fatalf("an over-cap upload left a file: %v", err)
		}
	})

	t.Run("unsafe question id", func(t *testing.T) {
		if _, err := storeUpload(run, "../q", "x", strings.NewReader("d"), 10); err == nil {
			t.Fatal("storeUpload() took a question id with a separator")
		}
	})
}
