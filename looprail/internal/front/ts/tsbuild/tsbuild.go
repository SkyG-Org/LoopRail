// Package tsbuild is how go generate builds a page's TypeScript, as its
// tsconfig.json says: where tsc writes the compiled scripts, and the hash
// of the sources they were compiled from. The stamp command writes both
// into the page's package, and a test binary that loads the package's
// scripts holds them to their sources with them (Fresh).
package tsbuild

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// NotBuilt is what a person runs when a page's scripts are missing or older
// than their sources.
const NotBuilt = `the page's scripts are not built: run "go generate ./..." in looprail/ (or looprail-dev gen)`

// Config is what tsbuild reads of a tsconfig.json: its rootDir, its outDir
// and its include globs, each relative to the folder that holds it.
type Config struct {
	Dir     string
	RootDir string
	OutDir  string
	Include []string
}

// Read reads the tsconfig.json in dir.
func Read(dir string) (Config, error) {
	b, err := os.ReadFile(filepath.Join(dir, "tsconfig.json"))
	if err != nil {
		return Config{}, err
	}
	var raw struct {
		CompilerOptions struct {
			RootDir string `json:"rootDir"`
			OutDir  string `json:"outDir"`
		} `json:"compilerOptions"`
		Include []string `json:"include"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Config{}, fmt.Errorf("%s: %w", filepath.Join(dir, "tsconfig.json"), err)
	}
	c := Config{Dir: dir, RootDir: raw.CompilerOptions.RootDir, OutDir: raw.CompilerOptions.OutDir, Include: raw.Include}
	if c.RootDir == "" || c.OutDir == "" {
		return Config{}, fmt.Errorf("%s sets no rootDir or no outDir", filepath.Join(dir, "tsconfig.json"))
	}
	return c, nil
}

// Root is the folder the compiled scripts keep their paths under.
func (c Config) Root() string { return filepath.Join(c.Dir, filepath.FromSlash(c.RootDir)) }

// Out is the folder tsc writes the compiled scripts to.
func (c Config) Out() string { return filepath.Join(c.Dir, filepath.FromSlash(c.OutDir)) }

// Sources are the .ts files the tsconfig compiles, sorted, with the
// tsconfig.json itself first. An include is a folder's **/*.ts.
func (c Config) Sources() ([]string, error) {
	seen := map[string]bool{}
	var files []string
	for _, glob := range c.Include {
		base, ok := strings.CutSuffix(glob, "**/*.ts")
		if !ok {
			return nil, fmt.Errorf("%s: the include %q is not a folder's **/*.ts", filepath.Join(c.Dir, "tsconfig.json"), glob)
		}
		err := filepath.WalkDir(filepath.Join(c.Dir, filepath.FromSlash(base)), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != ".ts" || seen[p] {
				return err
			}
			seen[p] = true
			files = append(files, p)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return append([]string{filepath.Join(c.Dir, "tsconfig.json")}, files...), nil
}

// Hash is the hash of the tsconfig.json in dir and of every source it
// compiles: each one's path under the tsconfig's root and its bytes.
func Hash(dir string) (string, error) {
	c, err := Read(dir)
	if err != nil {
		return "", err
	}
	files, err := c.Sources()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(c.Root(), f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", filepath.ToSlash(rel), len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Stale says why the scripts built from the tsconfig in dir, with the hash
// built, are not those of its sources now, or nil when they are.
func Stale(dir, built string) error { return stale(dir, filepath.ToSlash(dir), built) }

func stale(dir, name, built string) error {
	now, err := Hash(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", NotBuilt, err)
	}
	if now != built {
		return fmt.Errorf("%s: the sources of %s changed since the last build", NotBuilt, name)
	}
	return nil
}

// Fresh is Stale for the package that carries a page's scripts, which calls
// it as it loads them: sources is the page's tsconfig folder from the root
// of the module, and built the hash stamp wrote. In a test binary it finds
// the module's root from where this file was compiled, so a test of any
// package that loads the scripts, itself or through another package, fails
// on scripts older than their sources. Outside a test it checks nothing: a
// released binary carries no sources.
func Fresh(sources, built string) error {
	if !testing.Testing() {
		return nil
	}
	root, ok := checkout()
	if !ok {
		return nil
	}
	return stale(filepath.Join(root, filepath.FromSlash(sources)), sources, built)
}

// checkout is the root of the module this test binary was built from: from
// the path this file was compiled at, or under -trimpath from the folder
// the test runs in. It is not found when neither is in the checkout, as in
// a test binary that runs itself as the command in a temporary folder
// after -trimpath; the first run of that binary, in its package's folder,
// checked the scripts already.
func checkout() (string, bool) {
	var from []string
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		from = append(from, filepath.Dir(file))
	}
	if here, err := os.Getwd(); err == nil {
		from = append(from, here)
	}
	for _, dir := range from {
		if root, err := ModuleRoot(dir); err == nil {
			return root, true
		}
	}
	return "", false
}

// ModuleRoot is the folder of the go.mod that holds dir.
func ModuleRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("no go.mod holds %s", dir)
		}
	}
}
