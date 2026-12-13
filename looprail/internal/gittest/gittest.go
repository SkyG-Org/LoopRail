// Package gittest keeps a test that runs git in a folder of its own away
// from the repository the test binary was started in.
//
// A test that runs git, itself or through the code it tests, calls Isolate
// first. Otherwise, run from a Git hook, it inherits GIT_DIR,
// GIT_INDEX_FILE and the other variables that point git at the outer
// repository, and writes to that repository's index.
package gittest

import (
	"os"
	"testing"
)

// locating are the variables through which git finds a repository, its
// index and its objects instead of looking in its working folder. A git
// hook exports several of them, so a git command a test runs from a
// pre-commit hook would otherwise read and write the outer repository.
var locating = []string{
	"GIT_DIR",
	"GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_INDEX_FILE",
	"GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_COMMON_DIR",
	"GIT_PREFIX",
	"GIT_GRAFT_FILE",
	"GIT_SHALLOW_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE",
	"GIT_INTERNAL_SUPER_PREFIX",
}

// Isolate unsets, until t ends, the variables through which git finds a
// repository, so every git the test runs, its own or the code's under test,
// finds the repository of the folder it runs in. Like t.Setenv, it must not
// be called from a parallel test.
func Isolate(t testing.TB) {
	t.Helper()
	for _, name := range locating {
		// t.Setenv restores the value when t ends, and refuses a parallel test.
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}
