package acptest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// The sign-in methods -auth-methods advertises, each as a real harness
// signs in:
//
//	browser   an agent method that opens a link whose redirect_uri is a
//	          loopback address it listens at, then waits for the browser
//	          to come back there, as codex-acp does
//	device    an agent method that opens a device-code link, then waits
//	          for the file <-auth-file>.approved, which stands for the
//	          person approving it, as grok does
//	terminal  a terminal method, the fake run again with -terminal-login,
//	          which asks for a code on its terminal, as claude does; only
//	          to a client that runs terminal sign-ins
//	noop      an agent method that returns at once and signs nothing in,
//	          as goose does
//
// Each that signs in creates -auth-file, which -auth-required and
// -auth-on-prompt then take as signed in, and logout removes.
const (
	AuthBrowser  = "browser"
	AuthDevice   = "device"
	AuthTerminal = "terminal"
	AuthNoop     = "noop"
)

// DeviceLink is the link the device method opens.
const DeviceLink = "https://auth.example.test/device?user_code=FAKE-1234"

// TerminalPrompt is what the terminal sign-in asks before it reads the
// code.
const TerminalPrompt = "Paste the code from https://auth.example.test/code here: "

// Approve stands for a person approving the device code of the fake whose
// -auth-file is authFile.
func Approve(authFile string) error {
	return os.WriteFile(authFile+".approved", nil, 0o644)
}

func (a *agent) signedIn() bool {
	if a.opt.authFile == "" {
		return false
	}
	_, err := os.Stat(a.opt.authFile)
	return err == nil
}

func (a *agent) signIn() error {
	if a.opt.authFile == "" {
		return errors.New("the fake has no -auth-file")
	}
	return os.WriteFile(a.opt.authFile, []byte("signed in\n"), 0o600)
}

// refused says session/new or a prompt is refused for want of a sign-in.
func (a *agent) refused(on bool) bool {
	return on && !a.signedIn()
}

func (a *agent) authMethods(terminal bool) []acp.AuthMethod {
	var out []acp.AuthMethod
	for _, m := range strings.Split(a.opt.authMethods, ",") {
		desc := "Sign in with " + m
		switch m {
		case AuthBrowser, AuthDevice, AuthNoop:
			out = append(out, acp.AuthMethod{Agent: &acp.AuthMethodAgent{Id: m, Name: m, Description: &desc}})
		case AuthTerminal:
			if !terminal {
				continue
			}
			out = append(out, acp.AuthMethod{Terminal: &acp.AuthMethodTerminalInline{Id: m, Name: m, Description: &desc, Type: "terminal", Args: a.terminalArgs()}})
		}
	}
	return out
}

// terminalArgs are the arguments that run the fake again as its terminal
// sign-in, after the first word of its command.
func (a *agent) terminalArgs() []string {
	i := slices.Index(os.Args, marker)
	return append(slices.Clone(os.Args[1:i+1]), "-terminal-login", "-auth-file", a.opt.authFile)
}

func (a *agent) Authenticate(ctx context.Context, p acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	switch p.MethodId {
	case AuthNoop:
		return acp.AuthenticateResponse{}, nil
	case AuthDevice:
		if err := openBrowser(DeviceLink); err != nil {
			return acp.AuthenticateResponse{}, err
		}
		for {
			if _, err := os.Stat(a.opt.authFile + ".approved"); err == nil {
				return acp.AuthenticateResponse{}, a.signIn()
			}
			select {
			case <-ctx.Done():
				return acp.AuthenticateResponse{}, ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
	case AuthBrowser:
		return acp.AuthenticateResponse{}, a.browserSignIn(ctx)
	}
	return acp.AuthenticateResponse{}, acp.NewInvalidParams(map[string]any{"methodId": p.MethodId})
}

// browserSignIn opens a link that comes back to a loopback address, and
// waits there for a code.
func (a *agent) browserSignIn(ctx context.Context) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	redirect := "http://" + ln.Addr().String() + "/auth/callback"
	got := make(chan string, 1)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if r.URL.Path != "/auth/callback" || code == "" {
			http.Error(w, "no code", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "<h1>Signed in</h1>")
		select {
		case got <- code:
		default:
		}
	})}
	go srv.Serve(ln)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	link := "https://auth.example.test/oauth/authorize?client_id=fake&redirect_uri=" + url.QueryEscape(redirect) + "&state=s1"
	if err := openBrowser(link); err != nil {
		return err
	}
	select {
	case <-got:
		return a.signIn()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// openBrowser opens link as a harness does: with $BROWSER, else xdg-open.
func openBrowser(link string) error {
	name := os.Getenv("BROWSER")
	if name == "" {
		name = "xdg-open"
	}
	if err := exec.Command(name, link).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "fake agent: could not open a browser (%v); open %s\n", err, link)
	}
	return nil
}

func (a *agent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	if a.opt.authFile != "" {
		os.Remove(a.opt.authFile)
		os.Remove(a.opt.authFile + ".approved")
	}
	return acp.LogoutResponse{}, nil
}

// terminalLogin is the terminal sign-in: it asks for a code and signs in
// with any that is not empty.
func terminalLogin(authFile string) int {
	fmt.Println("Signing in to the fake harness.")
	fmt.Print(TerminalPrompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(line) == "" {
		fmt.Println("No code given.", err)
		return 1
	}
	if err := os.WriteFile(authFile, []byte("signed in\n"), 0o600); err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Println("Signed in.")
	return 0
}
