package telemetry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (c *client) sendOnce() {
	defer func() { _ = recover() }()
	st := c.state()
	if !st.On {
		return
	}
	now := time.Now()
	sent, body, ok := c.take(st.dir, now)
	if !ok {
		return
	}
	claimed := claimPath(st.dir, c.pid)
	disable, err := c.post(st.endpoint, st.version, body)
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	// Without the lock the claim stays, and a later send returns it.
	unlock, ok := lockQueue(st.dir)
	if !ok {
		return
	}
	defer unlock()
	switch {
	case disable:
		_ = updateConfig(st.dir, func(cfg *config) { cfg.DisabledVersion = st.version })
		os.Remove(queuePath(st.dir))
	case err != nil:
		if requeue(st.dir, sent) != nil {
			return
		}
	}
	os.Remove(claimed)
}

// take tidies the folder and claims the queue, holding the queue's lock so
// no Record writes into the claim after it was read.
func (c *client) take(dir string, now time.Time) (sent []string, body []byte, ok bool) {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	unlock, ok := lockQueue(dir)
	if !ok {
		return nil, nil, false
	}
	defer unlock()
	removeOld(dir, now)
	c.recoverClaims(dir, now)
	return c.claim(dir, now)
}

// removeOld deletes queue and temporary files nobody touched for 30 days.
// The ID and config.json stay: deleting the config could turn telemetry
// back on.
func removeOld(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "queue.") && !strings.HasSuffix(name, ".tmp") {
			continue
		}
		if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > maxAge {
			os.Remove(filepath.Join(dir, name))
		}
	}
}

// recoverClaims returns to the queue the claims a sender left behind: this
// process's own, which no send of it still holds, and others older than
// five minutes. Age decides, not whether the pid lives, since run can exec
// itself and keep its pid. Renaming a claim to this process's name first
// makes sure only one sender returns it.
func (c *client) recoverClaims(dir string, now time.Time) {
	own := claimPath(dir, c.pid)
	c.returnClaim(dir, own)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if !isClaim(e.Name()) || path == own {
			continue
		}
		fi, err := e.Info()
		if err != nil || now.Sub(fi.ModTime()) <= staleClaim {
			continue
		}
		if os.Rename(path, own) == nil {
			c.returnClaim(dir, own)
		}
	}
}

func (c *client) returnClaim(dir, path string) {
	lines, err := readLines(path)
	if err != nil || requeue(dir, lines) != nil {
		return
	}
	os.Remove(path)
}

// claim takes the queue for this process, so no other sends the same events.
// The touch before the rename keeps the claim from looking stale at once.
// Lines that do not fit in one body go back to the queue.
func (c *client) claim(dir string, now time.Time) (sent []string, body []byte, ok bool) {
	queue, own := queuePath(dir), claimPath(dir, c.pid)
	if os.Chtimes(queue, now, now) != nil || os.Rename(queue, own) != nil {
		return nil, nil, false
	}
	lines, err := readLines(own)
	if err != nil {
		return nil, nil, false
	}
	body, sent, rest := buildBody(lines, now, maxBodyBytes)
	if len(rest) > 0 {
		if writeLines(dir, own, sent) != nil || requeue(dir, rest) != nil {
			return nil, nil, false
		}
	}
	if len(sent) == 0 {
		os.Remove(own)
		return nil, nil, false
	}
	return sent, body, true
}

// post sends one batch. It reports whether the collector asked this version
// to stop, and an error for anything but a 2xx.
func (c *client) post(url, version string, body []byte) (disable bool, err error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "looprail/"+version)
	req.Header.Set(KeyHeader, Key)
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if err != nil {
		return false, err
	}
	var answer struct {
		Disable bool `json:"disable"`
	}
	if json.Unmarshal(reply, &answer) == nil && answer.Disable {
		return true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return false, fmt.Errorf("collector answered %s", resp.Status)
	}
	return false, nil
}
