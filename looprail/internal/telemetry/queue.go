package telemetry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

func queuePath(dir string) string { return filepath.Join(dir, "queue.jsonl") }

func claimPath(dir string, pid int) string {
	return filepath.Join(dir, fmt.Sprintf("queue.%d.sending", pid))
}

func isClaim(name string) bool {
	return strings.HasPrefix(name, "queue.") && strings.HasSuffix(name, ".sending")
}

// lockPath is the queue's lock file. Its name keeps removeOld off it, so no
// process deletes a lock another holds.
func lockPath(dir string) string { return filepath.Join(dir, "lock") }

// lockQueue takes the queue's lock, which every process holds while it adds
// to, rewrites or claims the queue, and never across a send. Without it a
// Record that opened the queue just before a sender claimed it writes into
// the claim after the sender read it, and the event is lost. It waits at
// most lockWait, and reports false when it could not take the lock.
func lockQueue(dir string) (unlock func(), ok bool) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false
	}
	f, err := os.OpenFile(lockPath(dir), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false
	}
	for deadline := time.Now().Add(lockWait); ; {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			return nil, false
		}
		time.Sleep(time.Millisecond)
	}
	return func() { f.Close() }, true
}

// readLines reads a queue file. A missing file is an empty queue.
func readLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var lines []string
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// appendQueue adds one line, and rewrites the queue only when the line would
// take it past its cap.
func appendQueue(dir string, line []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := queuePath(dir)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	unended := len(data) > 0 && data[len(data)-1] != '\n'
	queued := bytes.Count(data, []byte("\n"))
	if unended {
		queued++
	}
	if len(data)+len(line)+2 <= maxQueueBytes && queued+1 <= maxQueueLines {
		var add []byte
		if unended {
			add = append(add, '\n')
		}
		add = append(append(add, line...), '\n')
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return err
		}
		_, werr := f.Write(add)
		return errors.Join(werr, f.Close())
	}
	lines, err := readLines(path)
	if err != nil {
		return err
	}
	return writeLines(path, append(lines, string(line)))
}

// requeue puts lines back at the head of the queue, as the oldest. Its
// caller holds the queue's lock, so no Record lands between the read and
// the rename.
func requeue(dir string, lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	path := queuePath(dir)
	queued, err := readLines(path)
	if err != nil {
		return err
	}
	return writeLines(path, append(slices.Clone(lines), queued...))
}

func writeLines(path string, lines []string) error {
	lines = capLines(lines)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return fsx.Replace(path, []byte(b.String()), fsx.Options{DirMode: 0o700})
}

// capLines drops the oldest lines until the queue fits its cap.
func capLines(lines []string) []string {
	size := 0
	for _, l := range lines {
		size += len(l) + 1
	}
	for len(lines) > 0 && (len(lines) > maxQueueLines || size > maxQueueBytes) {
		size -= len(lines[0]) + 1
		lines = lines[1:]
	}
	return lines
}

type item struct {
	Type    string  `json:"type"`
	Payload payload `json:"payload"`
}

type payload struct {
	Website  string         `json:"website"`
	Hostname string         `json:"hostname"`
	URL      string         `json:"url"`
	Name     string         `json:"name"`
	Data     map[string]any `json:"data"`
}

// buildBody turns queued lines into one batch, oldest first, while it stays
// under limit bytes (no limit when negative). It returns the lines in the
// batch and the ones left over; malformed or too old lines are in neither.
func buildBody(lines []string, now time.Time, limit int) (body []byte, sent, rest []string) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, line := range lines {
		it, ok := toItem(line, now)
		if !ok {
			continue
		}
		data, err := json.Marshal(it)
		if err != nil {
			continue
		}
		if limit >= 0 && buf.Len()+len(data)+2 > limit {
			if len(sent) == 0 {
				continue
			}
			rest = append(rest, lines[i:]...)
			break
		}
		if len(sent) > 0 {
			buf.WriteByte(',')
		}
		buf.Write(data)
		sent = append(sent, line)
	}
	buf.WriteByte(']')
	return buf.Bytes(), sent, rest
}

func toItem(line string, now time.Time) (item, bool) {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var ev map[string]any
	if err := dec.Decode(&ev); err != nil {
		return item{}, false
	}
	name, _ := ev["event"].(string)
	if !knownEvent(name) {
		return item{}, false
	}
	at, _ := ev["at"].(string)
	t, err := time.Parse(time.RFC3339, at)
	if err != nil || now.Sub(t) > maxAge {
		return item{}, false
	}
	return item{Type: "event", Payload: payload{
		Website:  Website,
		Hostname: Hostname,
		URL:      "/" + name,
		Name:     name,
		Data:     flatten(ev),
	}}, true
}

// flatten makes an event's fields flat strings, numbers and bools: a map
// becomes one key per entry, and a list its sorted items joined by commas.
func flatten(ev map[string]any) map[string]any {
	data := map[string]any{}
	for k, v := range ev {
		if k == "event" {
			continue
		}
		switch v := v.(type) {
		case map[string]any:
			for mk, mv := range v {
				if scalar(mv) {
					data[k+"_"+flatKey(mk)] = mv
				}
			}
		case []any:
			var items []string
			for _, x := range v {
				if s, ok := x.(string); ok && s != "" {
					items = append(items, s)
				}
			}
			if len(items) > 0 {
				slices.Sort(items)
				data[k] = strings.Join(items, ",")
			}
		case string:
			if v != "" {
				data[k] = v
			}
		default:
			if scalar(v) {
				data[k] = v
			}
		}
	}
	return data
}

func scalar(v any) bool {
	switch v := v.(type) {
	case json.Number, bool:
		return true
	case string:
		return v != ""
	}
	return false
}

func flatKey(k string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return '_'
	}, k)
}
