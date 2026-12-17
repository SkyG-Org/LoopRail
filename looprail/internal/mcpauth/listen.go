package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/httpx"
)

// DefaultRedirect is the address on this machine the browser comes back
// to. It stays the same from run to run: a client looprail registered
// itself keeps it, and a client registered ahead of time must allow it.
const DefaultRedirect = "http://127.0.0.1:33418/callback"

// callback is what the browser brought back.
type callback struct {
	code, state, iss string
	// err is the authorization server's error, with its description, and
	// errCode the error alone.
	err, errCode string
}

// listener takes the browser's return at the redirect address while one
// sign-in waits for it.
type listener struct {
	srv *http.Server
	got chan callback

	mu sync.Mutex
	// want is the state of the sign-in that waits.
	want string
}

// errBusy is a redirect address another process listens at.
var errBusy = errors.New("the redirect address is in use")

// listen starts listening at redirect.
func listen(redirect string) (*listener, error) {
	u, err := url.Parse(redirect)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", u.Host)
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, errBusy
	}
	if err != nil {
		return nil, err
	}
	l := &listener{got: make(chan callback, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc(u.Path, l.serve)
	l.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go l.srv.Serve(ln)
	return l, nil
}

func (l *listener) expect(state string) {
	l.mu.Lock()
	l.want = state
	l.mu.Unlock()
}

func (l *listener) serve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cb := callback{code: q.Get("code"), state: q.Get("state"), iss: q.Get("iss")}
	if e := q.Get("error"); e != "" {
		cb.errCode = e
		cb.err = strings.TrimSpace(e + ": " + q.Get("error_description"))
		cb.err = strings.TrimSuffix(cb.err, ":")
	}
	l.mu.Lock()
	want := l.want
	l.mu.Unlock()
	switch {
	case want == "" || cb.state != want:
		page(w, http.StatusConflict, "Looprail is not waiting for this sign-in", "This address belongs to a sign-in that has ended or is not this one. Open the newest link the run shows.")
		return
	case cb.err == "" && cb.code == "":
		page(w, http.StatusBadRequest, "No sign-in in this address", "The address holds no code from the authorization server.")
		return
	}
	select {
	case l.got <- cb:
	default:
		page(w, http.StatusConflict, "Looprail already has this sign-in", "Go back to looprail.")
		return
	}
	if cb.err != "" {
		page(w, http.StatusOK, "The sign-in failed", "The authorization server answered "+cb.err+". Go back to looprail to try again.")
		return
	}
	page(w, http.StatusOK, "Signed in", "Looprail has the sign-in. You can close this page and go back to looprail.")
}

func page(w http.ResponseWriter, status int, title, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>%s</title><h1>%s</h1><p>%s</p>\n", html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}

func (l *listener) close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	l.srv.Shutdown(ctx)
}

// Deliver hands pasted, the address a browser ended on, to redirect, the
// redirect address on this machine the sign-in waits at, as the browser
// would have. It fails when pasted is not at redirect, its scheme, host,
// port and path alike, or holds no query, or when no sign-in waits there
// for it: no other address of this machine is ever asked.
func Deliver(ctx context.Context, redirect, pasted string) error {
	want, err := url.Parse(redirect)
	if err != nil {
		return err
	}
	u, err := url.Parse(strings.TrimSpace(pasted))
	if err != nil || u.Scheme != want.Scheme || u.Host != want.Host || u.Path != want.Path {
		return errors.New("the address is not the one the browser ended on: it starts with " + redirect)
	}
	if u.RawQuery == "" {
		return errors.New("the address holds no answer of the authorization server: copy the whole address, with what follows ?")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	client := &http.Client{CheckRedirect: httpx.NoRedirects}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("no looprail sign-in waits at " + redirect)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("looprail did not take the address: %s", pageTitle(string(b), resp.Status))
	}
	return nil
}

// pageTitle is the title of a page this package served, else fallback.
func pageTitle(body, fallback string) string {
	_, rest, ok := strings.Cut(body, "<h1>")
	if !ok {
		return fallback
	}
	title, _, _ := strings.Cut(rest, "</h1>")
	return html.UnescapeString(title)
}

// answeredError is the error the authorization server sent the browser
// back with.
type answeredError struct{ code, text string }

func (e *answeredError) Error() string { return "the authorization server answered " + e.text }
