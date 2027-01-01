package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
)

//go:embed offidia.html
var seed []byte

const document = "offidia.html"

var (
	invalid = errors.New("invalid or incomplete offidia HTML")
	stale   = errors.New("version conflict")
)

type store struct {
	dir  *os.File
	path string
	mu   sync.Mutex
	tag  string
}

func regular(path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s must be a regular file", path)
	}
	return true, nil
}

func initialize(dir string) (*store, error) {
	d, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	s := &store{dir: d, path: filepath.Join(dir, document)}
	if err = s.start(); err != nil {
		d.Close()
		return nil, err
	}
	return s, nil
}

func (s *store) start() error {
	if err := syscall.Flock(int(s.dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("cannot lock data directory: %w", err)
	}
	present, err := regular(s.path)
	if err != nil {
		return err
	}
	backup, err := regular(s.path + ".bak")
	if err != nil {
		return err
	}
	if !present && backup {
		return errors.New("missing offidia.html with existing backup; restore manually")
	}
	for _, suffix := range []string{".previous", ".next"} {
		if ok, err := regular(s.path + suffix); ok || err != nil {
			return errors.New("interrupted backup transaction; inspect data directory before restarting")
		}
	}
	if !present {
		names, err := s.dir.Readdirnames(1)
		if err != nil && err != io.EOF {
			return err
		}
		if len(names) > 0 {
			return errors.New("missing offidia.html in nonempty directory; inspect files before initializing")
		}
		_, err = s.save(context.Background(), bytes.NewReader(seed), "")
		return err
	}
	probe, err := os.CreateTemp(s.dir.Name(), ".upload-")
	if err != nil {
		return err
	}
	if err = probe.Close(); err != nil {
		return err
	}
	if err = os.Remove(probe.Name()); err != nil {
		return err
	}
	f, err := s.open()
	if err != nil {
		return err
	}
	defer f.Close()
	s.tag, err = inspect(io.Discard, f)
	return err
}

func (s *store) open() (*os.File, error) {
	return os.OpenFile(s.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

var envelope = regexp.MustCompile(`<script type="application/offidia[+]json" id="offidia-doc">\s{0,8}\{\s{0,8}"format"\s{0,4}:\s{0,4}"offidia/(notes|encrypted)"`)

// Keep enough overlap for a marker split across two reads. Payloads, including
// encrypted documents and base64 assets, are opaque and can have very long lines.
func inspect(dst io.Writer, src io.Reader) (string, error) {
	h := sha256.New()
	w := io.MultiWriter(dst, h)
	buf := make([]byte, 32768+256)
	found, closed := false, false
	keep := 0
	var total int64
	for {
		n, err := src.Read(buf[keep:])
		if n > 0 {
			block := buf[:keep+n]
			if _, e := w.Write(block[keep:]); e != nil {
				return "", e
			}
			total += int64(n)
			if total >= 15 && total-int64(n) < 15 && !bytes.EqualFold(block[:15], []byte("<!doctype html>")) {
				return "", invalid
			}
			if !found {
				if loc := envelope.FindIndex(block); loc != nil {
					found = true
					block = block[loc[1]:]
				}
			}
			if found && !closed {
				if i := bytes.Index(block, []byte("</script>")); i >= 0 {
					if !bytes.HasSuffix(bytes.TrimSpace(block[:i]), []byte("}")) {
						return "", invalid
					}
					closed = true
				}
			}
			end := len(block)
			keep = min(end, 256)
			copy(buf, block[end-keep:end])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if !closed || !bytes.HasSuffix(bytes.TrimSpace(buf[:keep]), []byte("</html>")) {
		return "", invalid
	}
	return fmt.Sprintf(`"%x"`, h.Sum(nil)), nil
}

func (s *store) save(ctx context.Context, r io.Reader, match string) (string, error) {
	f, err := os.CreateTemp(s.dir.Name(), ".upload-")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	tag, err := inspect(f, r)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if match != s.tag {
		return "", stale
	}
	if tag == s.tag {
		return tag, nil
	}
	if match == "" {
		// Never replace a file that appeared during initialization.
		if err = os.Link(f.Name(), s.path); err != nil {
			return "", err
		}
	} else if err = s.replace(f.Name(), tag); err != nil {
		return "", err
	}
	s.tag = tag // Rename is visible even if the durability barrier fails.
	return tag, s.dir.Sync()
}

func (s *store) replace(upload, tag string) error {
	bak, next, old := s.path+".bak", s.path+".next", s.path+".previous"
	exists, err := regular(bak)
	if err != nil {
		return err
	}
	if err = os.Link(s.path, next); err != nil {
		return err
	}
	defer os.Remove(next)
	if exists {
		if err = os.Link(bak, old); err != nil {
			return err
		}
	}
	if err = os.Rename(next, bak); err != nil {
		if exists {
			os.Remove(old)
		}
		return err
	}
	if err = s.dir.Sync(); err == nil {
		err = os.Rename(upload, s.path)
	}
	if err != nil {
		var rollback error
		if exists {
			rollback = os.Rename(old, bak)
		} else {
			rollback = os.Remove(bak)
		}
		return errors.Join(err, rollback, s.dir.Sync())
	}
	if exists {
		if err = os.Remove(old); err != nil {
			// The new document is already live. Keep the recovery link on error.
			s.tag = tag
			err = errors.Join(err, s.dir.Sync())
			return fmt.Errorf("committed but backup cleanup failed: %w", err)
		}
	}
	return nil
}
