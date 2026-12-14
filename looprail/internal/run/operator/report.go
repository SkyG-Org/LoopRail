package operator

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// reportsFile holds the operator's progress reports, one JSON line each,
// oldest first, each as report.post validated it.
const reportsFile = "reports.jsonl"

// ReportsPath is the path of reports.jsonl.
func (f *Folder) ReportsPath() string { return filepath.Join(f.root, reportsFile) }

// AppendReport adds the report r, its secrets hidden, as one line to the
// end of reports.jsonl, and returns it as saved.
func (f *Folder) AppendReport(r json.RawMessage) (json.RawMessage, error) {
	r, err := hideReport(f.hidden, r)
	if err != nil {
		return nil, err
	}
	var line bytes.Buffer
	if err := json.Compact(&line, r); err != nil {
		return nil, fmt.Errorf("the report: %w", err)
	}
	if err := os.MkdirAll(f.root, 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(f.ReportsPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	saved := json.RawMessage(bytes.Clone(line.Bytes()))
	line.WriteByte('\n')
	// One write, so two processes appending at once do not interleave.
	if _, err := file.Write(line.Bytes()); err != nil {
		file.Close()
		return nil, err
	}
	return saved, file.Close()
}

// Reports reads every report in reports.jsonl, oldest first. With no
// reports.jsonl there are none.
func (f *Folder) Reports() ([]json.RawMessage, error) {
	b, err := os.ReadFile(f.ReportsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []json.RawMessage
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, len(b)+1)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if !json.Valid(line) {
			return nil, fmt.Errorf("%s: line %d is no JSON", reportsFile, n)
		}
		out = append(out, json.RawMessage(bytes.Clone(line)))
	}
	return out, sc.Err()
}

// hideReport is the report r with hide applied to each of its strings.
func hideReport(hide func(string) string, r json.RawMessage) (json.RawMessage, error) {
	var v any
	d := json.NewDecoder(bytes.NewReader(r))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, fmt.Errorf("the report: %w", err)
	}
	return json.Marshal(hideJSON(hide, v))
}
