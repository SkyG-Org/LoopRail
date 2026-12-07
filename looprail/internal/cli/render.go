package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/browser"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

// renderHooks lets tests open the page without a browser and learn where
// the fallback server listens.
type renderHooks struct {
	open    func(path string) error
	serving func(url string)
	// stdin is where a person answers the offer to update a looprail of an
	// older spec major, nil for none.
	stdin io.Reader
}

func init() {
	register(&node{
		name: "render", group: "Looprails", position: 30, usage: "[looprail|folder]",
		summary: "Draw a looprail, or a folder's looprails, as one HTML page", example: "looprail render --out checks.html .agents/looprails/checks.toml",
		details: []string{
			"Draws a looprail, and every looprail it runs, as one HTML page that needs no network, to read it without running it: a Line view of each looprail top to bottom, each step's details, and Setup.",
			"A folder's page draws its .toml and .json looprails, not its subfolders', with an index and a chooser, and lists the files that do not load with their errors, which also go to stderr.",
			"With no argument, renders the project's .agents/looprails folder in the current directory, and fails when there is none.",
			"Writes looprail-<name>-*.html to the temp dir, prints its path and opens it with $BROWSER, or xdg-open or open. When none opens it, serves it on 127.0.0.1 until Ctrl-C.",
			"A looprail that does not load prints validate's errors on stderr and exits 2, before anything is written.",
			"At a terminal, without --raw or --out, a looprail, or one it runs, of an older spec major, or loading only once moved to the current spec, is offered migrate --write's update, and drawn once updated.",
		},
		arguments: []argument{{name: "looprail", complete: completeLooprail, about: "A looprail file, or a folder of looprails. The project's .agents/looprails when left out."}},
		values:    map[string]value{"out": {complete: completeFile}},
		conflicts: [][]string{{"raw", "out"}},
		exits: []exitCode{
			{0, "The page was written, printed or served. For a folder, at least one looprail rendered."},
			{1, "The page could not be written, printed or served."},
			{2, "The invocation was wrong, the looprail did not load, or no looprail of the folder rendered."},
		},
		flags: func(fs *flag.FlagSet) { renderFlags(fs) },
		run: func(c *call) int {
			return renderCmd(c.ctx, c.args, c.stdout, c.stderr, renderHooks{stdin: c.stdin})
		},
	})
}

// renderFlags registers the flags of render on fs.
func renderFlags(fs *flag.FlagSet) (out *string, raw *bool) {
	out = fs.String("out", "", "`file` write the page here and open nothing")
	raw = fs.Bool("raw", false, "print the page to stdout, and write and open nothing")
	return out, raw
}

func renderCmd(ctx context.Context, args []string, stdout, stderr io.Writer, h renderHooks) int {
	fs := newFlags("render", stderr)
	out, raw := renderFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintln(stderr, "looprail: render takes one looprail file or folder")
		return usageError(stderr, "render")
	}
	if *raw && *out != "" {
		fmt.Fprintln(stderr, "looprail: render takes --raw or --out, not both")
		return 2
	}
	target := catalog.LooprailsDir(".")
	if len(pos) == 1 {
		target = pos[0]
	} else if st, err := os.Stat(target); err != nil || !st.IsDir() {
		fmt.Fprintf(stderr, "looprail: %s is not a folder here: name a looprail file or folder\n", target)
		return usageError(stderr, "render")
	}
	ask := newMigrateAsk(ctx, h.stdin, stdout, !*raw && *out == "", true)
	page, name, code := buildPage(target, stderr, ask)
	if page == nil {
		return code
	}
	switch {
	case *raw:
		if _, err := stdout.Write(page); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 1
		}
		return 0
	case *out != "":
		if err := os.WriteFile(*out, page, 0o644); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "wrote %s\n", *out)
		return 0
	}
	path, err := writeTempPage(name, page)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s\n", path)
	open := h.open
	if open == nil {
		open = browser.Open
	}
	err = open(path)
	if err == nil {
		return 0
	}
	fmt.Fprintf(stderr, "looprail: could not open a browser: %v\n", err)
	if err := servePage(ctx, page, stdout, h.serving); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 1
	}
	return 0
}

// buildPage renders a file, or every looprail file of a folder, and names
// the page. The page can be stdout, so the errors validate prints go to
// stderr.
func buildPage(target string, stderr io.Writer, ask *migrateAsk) ([]byte, string, int) {
	if st, err := os.Stat(target); err == nil && st.IsDir() {
		return buildFolder(target, stderr, ask)
	}
	f, v := catalog.Load(target, ".")
	if !v.Valid {
		updated, hint := ask.offer(target, target)
		if updated {
			f, v = catalog.Load(target, ".")
		}
		if !v.Valid {
			io.WriteString(stderr, v.Text())
			io.WriteString(stderr, hint)
			return nil, "", 2
		}
	}
	page, err := render.HTML(f)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return nil, "", 1
	}
	return page, f.Name, 0
}

// buildFolder renders the looprails that load and lists the others with
// their errors, so one broken file does not hide the rest. The files that
// do not load get one offer to update them, and those it updates are loaded
// again.
func buildFolder(dir string, stderr io.Writer, ask *migrateAsk) ([]byte, string, int) {
	files, err := catalog.Files(dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return nil, "", 2
	}
	if len(files) == 0 {
		fmt.Fprintf(stderr, "looprail: %s holds no looprail files: render looks for its .toml and .json files\n", dir)
		return nil, "", 2
	}
	entries := make([]render.Entry, len(files))
	checks := make([]catalog.Validation, len(files))
	var failed []string
	for i, path := range files {
		entries[i].File, checks[i] = catalog.Load(path, ".")
		if !checks[i].Valid {
			failed = append(failed, path)
		}
	}
	hint := ""
	if len(failed) > 0 {
		var updated bool
		if updated, hint = ask.offer(dir, failed...); updated {
			for i, path := range files {
				if !checks[i].Valid {
					entries[i].File, checks[i] = catalog.Load(path, ".")
				}
			}
		}
	}
	loaded := 0
	for i, path := range files {
		entries[i].Path = path
		if !checks[i].Valid {
			entries[i].Errors = checks[i].ErrorText()
			io.WriteString(stderr, checks[i].Text())
			continue
		}
		loaded++
	}
	io.WriteString(stderr, hint)
	if loaded == 0 {
		fmt.Fprintf(stderr, "looprail: no looprail file in %s loads\n", dir)
		return nil, "", 2
	}
	page, err := render.Folder(dir, ".", entries)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return nil, "", 1
	}
	name := "looprails"
	if abs, err := filepath.Abs(dir); err == nil {
		name = filepath.Base(abs)
	}
	return page, name, 0
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func writeTempPage(name string, page []byte) (string, error) {
	name = strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-.")
	if name == "" {
		name = "looprail"
	}
	tmp, err := os.CreateTemp("", "looprail-"+name+"-*.html")
	if err != nil {
		return "", err
	}
	if _, err := tmp.Write(page); err != nil {
		tmp.Close()
		return "", err
	}
	return tmp.Name(), tmp.Close()
}

// servePage serves the page on a free port of 127.0.0.1 until ctx ends.
func servePage(ctx context.Context, page []byte, stdout io.Writer, serving func(string)) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	url := "http://" + ln.Addr().String() + "/"
	fmt.Fprintf(stdout, "serving %s until Ctrl-C\n", url)
	if serving != nil {
		serving(url)
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}
