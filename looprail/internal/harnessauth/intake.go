package harnessauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/httpx"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// intake takes the pastes and inputs of a sign-in's form at an address on
// this machine, so they reach the sign-in and never a run's replies. Its
// path is a random word, which only the form names.
type intake struct {
	srv  *http.Server
	addr string
}

func newIntake(take func(ctx context.Context, c events.AuthorizeChoice) error) (*intake, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	word := make([]byte, 16)
	rand.Read(word)
	path := "/" + hex.EncodeToString(word)
	in := &intake{addr: "http://" + ln.Addr().String() + path}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var c events.AuthorizeChoice
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&c); err != nil {
			http.Error(w, "the body is one authorize answer", http.StatusBadRequest)
			return
		}
		if err := take(r.Context(), c); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	in.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go in.srv.Serve(ln)
	return in, nil
}

func (in *intake) close() { in.srv.Close() }

// Deliver hands c, a paste or an input of a form of harnesses, to the
// form's intake, where its sign-in takes it.
func Deliver(ctx context.Context, intake string, c events.AuthorizeChoice) error {
	u, err := url.Parse(intake)
	if err != nil || u.Scheme != "http" || !httpx.Loopback(u.Hostname()) {
		return errors.New("the form's intake is no address on this machine")
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, intake, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{CheckRedirect: httpx.NoRedirects}).Do(req)
	if err != nil {
		return errors.New("no looprail sign-in waits at " + intake)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return errors.New(strings.TrimSpace(string(msg)))
	}
	return nil
}

// toRedirect hands pasted, the address the browser ended on, to redirect,
// where the harness waits for it, as the browser would have.
func toRedirect(ctx context.Context, redirect, pasted string) error {
	want, err := url.Parse(redirect)
	if err != nil {
		return err
	}
	u, err := url.Parse(strings.TrimSpace(pasted))
	if err != nil || u.Scheme != want.Scheme || u.Host != want.Host || u.Path != want.Path {
		return errors.New("the address is not the one the browser ended on: it starts with " + redirect)
	}
	if u.RawQuery == "" {
		return errors.New("the address holds no answer of the sign-in: copy the whole address, with what follows ?")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{CheckRedirect: httpx.NoRedirects}).Do(req)
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return errors.New("the harness no longer waits at " + redirect)
	}
	if err != nil {
		// A harness may stop listening as soon as it took the address,
		// before it answers; whether it signed in, the check after says.
		return nil
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("the harness did not take the address: %s", resp.Status)
	}
	return nil
}
