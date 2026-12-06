package askhuman

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// MaxAttachments is how many files one question may show.
	MaxAttachments = 10
	// MaxAttachmentSize is the largest file a question may show.
	MaxAttachmentSize = 20 << 20
	// MaxUploadSize is the largest file a person may send with an answer.
	MaxUploadSize = 20 << 20
	// MaxUploads is how many files a person may send for one question.
	MaxUploads = 10
	// MaxUploadTotal is the most bytes a person may send for one question,
	// all its files together.
	MaxUploadTotal = 100 << 20
)

// ResolveAttachments resolves each attachment of a question with
// ResolveAttachment, keeping its label.
func ResolveAttachments(atts []Attachment, workDir, runDir string) ([]Attachment, error) {
	if len(atts) > MaxAttachments {
		return nil, fmt.Errorf("%d attachments is more than the %d allowed", len(atts), MaxAttachments)
	}
	out := make([]Attachment, 0, len(atts))
	for _, a := range atts {
		resolved, err := ResolveAttachment(a.Path, workDir, runDir)
		if err != nil {
			return nil, err
		}
		resolved.Label = a.Label
		out = append(out, resolved)
	}
	return out, nil
}

// ResolveAttachment finds a file an agent attaches to a question. A relative
// path is from the step's working directory. Once its symlinks are followed,
// it must be a regular file under the working directory or the run folder,
// and no larger than MaxAttachmentSize.
func ResolveAttachment(path, workDir, runDir string) (Attachment, error) {
	return resolveAttachment(path, workDir, runDir, MaxAttachmentSize)
}

func resolveAttachment(path, workDir, runDir string, limit int64) (Attachment, error) {
	if strings.TrimSpace(path) == "" {
		return Attachment{}, errors.New("the attachment has no path")
	}
	full := path
	if !filepath.IsAbs(full) {
		full = filepath.Join(workDir, full)
	}
	target, err := filepath.EvalSymlinks(full)
	if err != nil {
		return Attachment{}, fmt.Errorf("attachment %s: %w", path, err)
	}
	if !underAny(target, workDir, runDir) {
		return Attachment{}, fmt.Errorf("attachment %s is outside the working directory and the run folder", path)
	}
	info, err := os.Stat(target)
	if err != nil {
		return Attachment{}, fmt.Errorf("attachment %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return Attachment{}, fmt.Errorf("attachment %s is not a regular file", path)
	}
	if info.Size() > limit {
		return Attachment{}, fmt.Errorf("attachment %s is %d bytes, more than the %d allowed", path, info.Size(), limit)
	}
	kind, err := mediaType(target)
	if err != nil {
		return Attachment{}, fmt.Errorf("attachment %s: %w", path, err)
	}
	return Attachment{Path: target, Size: info.Size(), Type: kind}, nil
}

// underAny reports that path is inside one of the roots, once each root's
// symlinks are followed too. A root that does not resolve holds nothing.
func underAny(path string, roots ...string) bool {
	for _, root := range roots {
		if root == "" {
			continue
		}
		rootTarget, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(rootTarget, path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

// mediaType is the file's media type by its extension, or else by its first
// bytes.
func mediaType(path string) (string, error) {
	if t := mime.TypeByExtension(filepath.Ext(path)); t != "" {
		return t, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	return http.DetectContentType(head[:n]), nil
}

// StoreUpload stores a file a person sent with an answer under
// <run folder>/questions/<question id>/, with its name made safe and a
// number added when the name is taken, and returns the stored path. A file
// over MaxUploadSize is refused and leaves nothing behind.
func StoreUpload(runDir, questionID, name string, r io.Reader) (string, error) {
	return storeUpload(runDir, questionID, name, r, MaxUploadSize)
}

func storeUpload(runDir, questionID, name string, r io.Reader, limit int64) (string, error) {
	if questionID == "" || questionID != safeName(questionID) {
		return "", fmt.Errorf("question id %q is not a safe folder name", questionID)
	}
	dir := filepath.Join(runDir, "questions", questionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("store upload: %w", err)
	}
	f, path, err := createFree(dir, safeName(name))
	if err != nil {
		return "", fmt.Errorf("store upload: %w", err)
	}
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > limit {
		err = fmt.Errorf("the file is more than the %d bytes allowed", limit)
	}
	if err != nil {
		os.Remove(path)
		return "", fmt.Errorf("store upload %s: %w", name, err)
	}
	return path, nil
}

// createFree creates name in dir, or name-1, name-2 and so on before its
// extension when the name is taken.
func createFree(dir, name string) (*os.File, string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; ; i++ {
		candidate := name
		if i > 0 {
			candidate = stem + "-" + strconv.Itoa(i) + ext
		}
		path := filepath.Join(dir, candidate)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, path, err
	}
}

// safeName is the last part of a file name a client gave, with no separator,
// no leading dot and no control character. A name with nothing left is
// "upload".
func safeName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == ':' {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if len(name) > 200 {
		// The last 200 bytes may start with a dot again.
		name = strings.TrimLeft(strings.ToValidUTF8(name[len(name)-200:], "_"), ".")
	}
	if name == "" {
		return "upload"
	}
	return name
}
