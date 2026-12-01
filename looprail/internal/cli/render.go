package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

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

func renderCmd(ctx context.Context, args []string, stdout, stderr io.Writer, h renderHooks) int {
	fs := newFlags("render", stderr)
	out := fs.String("out", "", "`file` write the page here and open nothing")
	raw := fs.Bool("raw", false, "print the page to stdout and open nothing")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintln(stderr, "looprail: render takes one looprail file or folder: looprail render [--raw | --out file] [looprail|folder]")
		return 2
	}
	if *raw && *out != "" {
		fmt.Fprintln(stderr, "looprail: render takes --raw or --out, not both")
		return 2
	}
	target := catalog.LooprailsDir(".")
	if len(pos) == 1 {
		target = pos[0]
	} else if st, err := os.Stat(target); err != nil || !st.IsDir() {
		fmt.Fprintf(stderr, "looprail: %s is not a folder here: name a looprail file or folder: looprail render [--raw | --out file] [looprail|folder]\n", target)
		return 2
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
		open = openBrowser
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

// openBrowser runs $BROWSER, or the desktop's opener when it is unset.
func openBrowser(path string) error {
	var argv []string
	if b := strings.Fields(os.Getenv("BROWSER")); len(b) > 0 {
		argv = b
	} else {
		switch runtime.GOOS {
		case "darwin":
			argv = []string{"open"}
		case "windows":
			return errors.New("no opener on this system; set $BROWSER")
		default:
			if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
				return errors.New("no display: DISPLAY and WAYLAND_DISPLAY are unset")
			}
			argv = []string{"xdg-open"}
		}
	}
	cmd := exec.Command(argv[0], append(argv[1:], path)...)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", argv[0], err)
	}
	return nil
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
