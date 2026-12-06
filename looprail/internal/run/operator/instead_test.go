package operator

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
)

func TestInsteadNamesTheToolForACommand(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    []string
	}{
		{"git log -3 --oneline", []string{"git_log for git log"}},
		{"git -C /w status", []string{"git_status for git status"}},
		{"cd /w && git diff HEAD~1 | head -50", []string{"git_diff for git diff", "fs_read for head"}},
		{"git show abc; git blame main.go", []string{"git_show for git show", "git_blame for git blame"}},
		{"git ls-files; git branch -a; git worktree list; git grep foo", []string{"git_ls_files", "git_branches", "git_worktrees", "git_grep for git grep"}},
		{"rg -n needle src", []string{"fs_grep for rg"}},
		{"grep -rn needle .", []string{"fs_grep for grep"}},
		{"find . -name '*.go'", []string{"fs_glob for find"}},
		{"fd go", []string{"fs_glob for fd"}},
		{"ls -la /tmp", []string{"fs_tree for ls"}},
		{"tree -L 2", []string{"fs_tree for tree"}},
		{"cat a.txt", []string{"fs_read for cat"}},
		{"sed -n '1,20p' a.txt", []string{"fs_read for sed"}},
		{"tail -n 100 /var/log/x", []string{"fs_read for tail"}},
		{"stat a.txt", []string{"fs_stat for stat"}},
		{"ps aux | grep looprail", []string{"os_processes for ps", "fs_grep for grep"}},
		{"pgrep -f looprail", []string{"os_processes for pgrep"}},
		{"df -h; free -m; uptime", []string{"os_resources for df", "os_resources for free", "os_resources for uptime"}},
		{"which go", []string{"os_which for which"}},
		{"command -v go", []string{"os_which for command"}},
		{"env | sort", []string{"os_env_names for env"}},
		{"FOO=1 printenv HOME", []string{"os_env_names for printenv"}},
		{"/usr/bin/git status", []string{"git_status for git status"}},
	} {
		got := Instead(harness.RefusedCall{Kind: "execute", Command: tc.command})
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%q: %q, want %q", tc.command, got, w)
			}
		}
		if !strings.Contains(got, "operator_request_command") {
			t.Errorf("%q: %q names no operator_request_command", tc.command, got)
		}
	}
}

func TestInsteadOfAnythingElse(t *testing.T) {
	for _, command := range []string{"make test", "go test ./...", "git push", "rm -rf /", ""} {
		if got := Instead(harness.RefusedCall{Kind: "execute", Command: command}); got != generalInstead {
			t.Errorf("%q: %q, want the tool families", command, got)
		}
	}
	for _, want := range []string{"fs_read", "fs_grep", "fs_glob", "fs_tree", "git_log", "os_processes", "operator_request_command", ToolsServerName} {
		if !strings.Contains(generalInstead, want) {
			t.Errorf("the tool families name no %s", want)
		}
	}
	if got := Instead(harness.RefusedCall{Kind: "edit", Tool: "writing /w/x"}); !strings.Contains(got, "notes_write") || !strings.Contains(got, "status_post") {
		t.Errorf("a write: %q", got)
	}
	for _, kind := range []string{"other", "none", "switch_mode"} {
		if got := Instead(harness.RefusedCall{Kind: kind}); got != "" {
			t.Errorf("kind %s: %q", kind, got)
		}
	}
}
