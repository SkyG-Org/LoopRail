package engine

import "testing"

func TestTallyCountsFilesOnceAndAddsToItsParent(t *testing.T) {
	root := NewTally(nil)
	child := NewTally(root)
	if root.Total() != nil {
		t.Fatalf("an empty tally totals %v", root.Total())
	}
	root.Add(Change{Added: 3, Read: []string{"/w/a", "/w/./a"}})
	child.Add(Change{Removed: 2, Read: []string{"/w/a", "/w/b"}})
	if got, want := *child.Total(), (Changes{Removed: 2, FilesRead: 2}); got != want {
		t.Errorf("the child totals %+v, want %+v", got, want)
	}
	if got, want := *root.Total(), (Changes{Added: 3, Removed: 2, FilesRead: 2}); got != want {
		t.Errorf("the root totals %+v, want %+v", got, want)
	}
}

func TestLatestKeepsTheLargerOfEachCount(t *testing.T) {
	a, b := &Changes{Added: 5, Removed: 1, FilesRead: 2}, &Changes{Added: 4, Removed: 3, FilesRead: 2}
	if got, want := *Latest(a, b), (Changes{Added: 5, Removed: 3, FilesRead: 2}); got != want {
		t.Errorf("Latest is %+v, want %+v", got, want)
	}
	if Latest(nil, b) != b || Latest(a, nil) != a {
		t.Error("Latest of one total and nil is not that total")
	}
}

func TestChangesString(t *testing.T) {
	var none *Changes
	for c, want := range map[*Changes]string{
		none: "-",
		{Added: 1231, Removed: 123, FilesRead: 42}: "+1231 -123, 42 files read",
		{FilesRead: 1}: "+0 -0, 1 file read",
	} {
		if got := c.String(); got != want {
			t.Errorf("%+v is %q, want %q", c, got, want)
		}
	}
}
