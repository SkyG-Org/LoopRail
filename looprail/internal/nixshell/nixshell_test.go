package nixshell

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

const missingNixText = "Missing Nix installation but enable_nix is on"

func writeFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func pathWithout(missing ...string) func(string) (string, error) {
	return func(tool string) (string, error) {
		if slices.Contains(missing, tool) {
			return "", exec.ErrNotFound
		}
		return "/bin/" + tool, nil
	}
}

func TestResolveEntersTheShell(t *testing.T) {
	argv := []string{"/bin/looprail", "run", "it's a file.toml"}
	flakeWrap := func(dir string) []string {
		return []string{"nix", "develop", dir, "-c", "/bin/looprail", "run", "it's a file.toml"}
	}
	flakePrefix := func(dir string) []string { return []string{"nix", "develop", dir, "-c"} }
	tests := []struct {
		name       string
		files      []string
		missing    []string
		wantPrefix func(dir string) []string
		wantWrap   func(dir string) []string
	}{
		{name: "flake only", files: []string{"flake.nix"}, wantPrefix: flakePrefix, wantWrap: flakeWrap},
		{name: "flake without nix-shell", files: []string{"flake.nix"}, missing: []string{"nix-shell"}, wantPrefix: flakePrefix, wantWrap: flakeWrap},
		{name: "both, flake wins", files: []string{"flake.nix", "shell.nix"}, wantPrefix: flakePrefix, wantWrap: flakeWrap},
		{
			name:    "shell.nix only",
			files:   []string{"shell.nix"},
			missing: []string{"nix"},
			wantPrefix: func(dir string) []string {
				return []string{"nix-shell", filepath.Join(dir, "shell.nix"), "--run"}
			},
			wantWrap: func(dir string) []string {
				return []string{"nix-shell", filepath.Join(dir, "shell.nix"), "--run", `'/bin/looprail' 'run' 'it'\''s a file.toml'`}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tt.files...)
			got, err := Resolve(dir, []string{"PATH=/bin"}, pathWithout(tt.missing...))
			if err != nil {
				t.Fatal(err)
			}
			if got.Inside {
				t.Error("Inside is set outside a Nix shell")
			}
			if want := tt.wantPrefix(dir); !slices.Equal(got.Prefix, want) {
				t.Errorf("Prefix = %q, want %q", got.Prefix, want)
			}
			if want := tt.wantWrap(dir); !slices.Equal(got.Wrap(argv), want) {
				t.Errorf("Wrap = %q, want %q", got.Wrap(argv), want)
			}
		})
	}
}

func TestResolveAlreadyInside(t *testing.T) {
	for _, value := range []string{"impure", "pure", ""} {
		t.Run("value "+value, func(t *testing.T) {
			lookPath := func(tool string) (string, error) {
				t.Errorf("looked up %s inside a Nix shell", tool)
				return "", exec.ErrNotFound
			}
			got, err := Resolve(t.TempDir(), []string{"PATH=/bin", "IN_NIX_SHELL=" + value}, lookPath)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Inside || len(got.Prefix) != 0 {
				t.Errorf("got %+v, want Inside with no prefix", got)
			}
			argv := []string{"looprail", "run"}
			if wrapped := got.Wrap(argv); !slices.Equal(wrapped, argv) {
				t.Errorf("Wrap = %q, want %q", wrapped, argv)
			}
		})
	}
}

func TestResolveIgnoresSimilarEnvNames(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, "flake.nix")
	got, err := Resolve(dir, []string{"NOT_IN_NIX_SHELL=1", "IN_NIX_SHELL_X=1"}, pathWithout())
	if err != nil {
		t.Fatal(err)
	}
	if got.Inside {
		t.Error("Inside is set by another variable")
	}
}

func TestResolveMissingTool(t *testing.T) {
	tests := []struct {
		name    string
		files   []string
		missing []string
		tool    string
	}{
		{name: "nix for a flake", files: []string{"flake.nix"}, missing: []string{"nix"}, tool: "nix"},
		{name: "nix for a flake beside shell.nix", files: []string{"flake.nix", "shell.nix"}, missing: []string{"nix"}, tool: "nix"},
		{name: "nix-shell for shell.nix", files: []string{"shell.nix"}, missing: []string{"nix-shell"}, tool: "nix-shell"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tt.files...)
			_, err := Resolve(dir, nil, pathWithout(tt.missing...))
			var missing *MissingNixError
			if !errors.As(err, &missing) {
				t.Fatalf("err = %v, want a MissingNixError", err)
			}
			if missing.Tool != tt.tool {
				t.Errorf("Tool = %q, want %q", missing.Tool, tt.tool)
			}
			if err.Error() != missingNixText {
				t.Errorf("text = %q, want %q", err.Error(), missingNixText)
			}
			if !errors.Is(err, exec.ErrNotFound) {
				t.Errorf("err = %v does not wrap the lookup error", err)
			}
		})
	}
}

func TestResolveNoShellFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "flake.nix"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Resolve(dir, nil, pathWithout("nix", "nix-shell"))
	var none *NoShellFileError
	if !errors.As(err, &none) {
		t.Fatalf("err = %v, want a NoShellFileError", err)
	}
	want := "enable_nix is on but " + dir + " has neither a flake.nix nor a shell.nix"
	if err.Error() != want {
		t.Errorf("text = %q, want %q", err.Error(), want)
	}
}

func TestResolveDoesNotSearchParents(t *testing.T) {
	parent := t.TempDir()
	writeFiles(t, parent, "flake.nix", "shell.nix")
	child := filepath.Join(parent, "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Resolve(child, nil, pathWithout())
	var none *NoShellFileError
	if !errors.As(err, &none) || none.Dir != child {
		t.Fatalf("err = %v, want a NoShellFileError for %s", err, child)
	}
}

func TestResolveMakesARelativeDirAbsolute(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "project")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(parent)

	_, err = Resolve("project", nil, pathWithout())
	var none *NoShellFileError
	if !errors.As(err, &none) || none.Dir != dir {
		t.Fatalf("err = %v, want a NoShellFileError for %s", err, dir)
	}

	writeFiles(t, dir, "flake.nix")
	got, err := Resolve("project", nil, pathWithout())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"nix", "develop", dir, "-c"}; !slices.Equal(got.Prefix, want) {
		t.Errorf("Prefix = %q, want %q", got.Prefix, want)
	}
}

func TestResolveReportsADirItCannotInspect(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, "file")
	notDir := filepath.Join(dir, "file")
	_, err := Resolve(notDir, nil, pathWithout())
	var inspect *InspectError
	if !errors.As(err, &inspect) {
		t.Fatalf("err = %v, want an InspectError", err)
	}
	if inspect.Dir != notDir {
		t.Errorf("Dir = %q, want %q", inspect.Dir, notDir)
	}
}
