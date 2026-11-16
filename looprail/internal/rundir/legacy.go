package rundir

import (
	"fmt"
	"os"
	"path/filepath"
)

// legacyName is the folder runs were kept in before the rename to
// looprails. migrate moves it once and leaves a link in its place, so a run
// started before the upgrade is still listed, shown and resumed, and an
// nbot-wf that is still running writes where looprail reads.
const legacyName = ".nbot-wf"

// dirName is the folder under a project or home that holds looprail's runs
// and slots.
const dirName = ".looprail"

// Base is project's looprail folder, moved there from the old one first
// when only that one exists.
func Base(project string) string {
	dir := filepath.Join(project, dirName)
	migrate(filepath.Join(project, legacyName), dir)
	return dir
}

func migrate(old, dir string) {
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return
	}
	if st, err := os.Lstat(old); err != nil || !st.IsDir() {
		return
	}
	if os.Rename(old, dir) != nil {
		return
	}
	_ = os.Symlink(dirName, old)
	fmt.Fprintf(os.Stderr, "looprail: moved the deprecated %s to %s; the link left in its place goes away in the next release\n", old, dir)
	// A .gitignore that names the old folder doesn't cover the new one.
	if _, err := os.Lstat(filepath.Join(dir, ".gitignore")); os.IsNotExist(err) {
		_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
	}
}

// IsBase says whether name is the name of the folder Base returns, or of
// the old one.
func IsBase(name string) bool { return name == dirName || name == legacyName }

// SlotsDir is where every run of one home shares the kind limits: see
// engine.KindSlots.
func SlotsDir(home string) string {
	return filepath.Join(Base(home), "slots")
}
