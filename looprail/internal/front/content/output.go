package content

import (
	"context"
	"io"
	"os"
	"time"
)

const followPoll = 250 * time.Millisecond

// Output is the whole output.log of a shell step, as a step event's
// output_log names it.
func (r *Reader) Output(rel string) ([]byte, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	return b, gone(rel, err)
}

// OutputFrom is what the output.log rel names holds past the byte offset
// from.
func (r *Reader) OutputFrom(rel string, from int64) ([]byte, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, gone(rel, err)
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// OutputRange is n bytes at most of the output.log rel names, from the
// byte offset from, and the size of the whole log. It reads only those
// bytes, however long the log is.
func (r *Reader) OutputRange(rel string, from, n int64) ([]byte, int64, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, gone(rel, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := info.Size()
	if from >= size {
		return nil, size, nil
	}
	b := make([]byte, min(n, size-from))
	got, err := f.ReadAt(b, from)
	if err != nil && err != io.EOF {
		return nil, 0, err
	}
	return b[:got], size, nil
}

// OutputTail is the last n bytes at most of the output.log rel names, and
// the size of the whole log. It reads only those bytes, however long the
// log is.
func (r *Reader) OutputTail(rel string, n int64) ([]byte, int64, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, gone(rel, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := info.Size()
	from := max(size-n, 0)
	b := make([]byte, size-from)
	got, err := f.ReadAt(b, from)
	if err != nil && err != io.EOF {
		return nil, 0, err
	}
	return b[:got], size, nil
}

// FollowOutput carries what is appended to the output.log rel names past
// the byte offset from, a piece at a time as it is written, until ctx ends,
// when it closes. A follow from 0 carries the whole file.
func (r *Reader) FollowOutput(ctx context.Context, rel string, from int64) (<-chan []byte, error) {
	p, err := r.path(rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, gone(rel, err)
	}
	out := make(chan []byte)
	go func() {
		defer close(out)
		defer f.Close()
		tick := time.NewTicker(followPoll)
		defer tick.Stop()
		buf := make([]byte, 64<<10)
		for {
			n, err := f.ReadAt(buf, from)
			if n > 0 {
				from += int64(n)
				select {
				case out <- append([]byte(nil), buf[:n]...):
				case <-ctx.Done():
					return
				}
				continue
			}
			if err != nil && err != io.EOF {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return out, nil
}
