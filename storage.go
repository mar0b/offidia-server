package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"
)

//go:embed .cache/offidia.html
var seed []byte

const (
	document     = "offidia.html"
	backupSuffix = ".bak"
	uploadPrefix = ".upload-"
)

var (
	invalid = errors.New("invalid or incomplete offidia HTML")
	changed = errors.New("document changed outside server; inspect data and restart")
	blocked = errors.New("storage needs inspection before further writes")
	stale   = errors.New("version conflict")
)

type store struct {
	dir          *os.File
	path         string
	mu           sync.Mutex
	tag          string
	info         os.FileInfo
	writeBlocked bool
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
	backup, err := regular(s.path + backupSuffix)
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
	// An interrupted upload may contain the only recoverable copy. Never delete it.
	entries, err := os.ReadDir(s.dir.Name())
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), uploadPrefix) {
			slog.Warn("unfinished upload found; inspect .upload-* files while stopped")
			break
		}
	}
	probe, err := os.CreateTemp(s.dir.Name(), uploadPrefix)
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
	s.info, err = f.Stat()
	if err != nil {
		return err
	}
	s.tag, err = inspect(nil, f)
	return err
}

func (s *store) open() (*os.File, error) {
	return os.OpenFile(s.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// Called with mu held. Reads may still work while writes are disabled.
func (s *store) blockWrites(err error) error {
	if !s.writeBlocked {
		s.writeBlocked = true
		slog.Error("writes disabled until restart; inspect /data before restarting", "error", err)
	}
	return err
}

// Called with mu held. A directory lock only excludes cooperating processes.
func (s *store) check(info os.FileInfo) error {
	if !os.SameFile(info, s.info) || info.Size() != s.info.Size() || !info.ModTime().Equal(s.info.ModTime()) {
		return s.blockWrites(changed)
	}
	return nil
}

// Open the inode and capture its validator together before streaming.
func (s *store) snapshot() (*os.File, os.FileInfo, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.open()
	if err != nil {
		return nil, nil, "", err
	}
	info, err := f.Stat()
	if err == nil {
		err = s.check(info)
	}
	if err != nil {
		f.Close()
		return nil, nil, "", err
	}
	return f, info, s.tag, nil
}

func removeTemp(path string) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		slog.Error("temporary file cleanup failed", "error", err)
	}
}

const docMarker = `<script type="application/offidia+json" id="offidia-doc">`

var envelope = regexp.MustCompile(regexp.QuoteMeta(docMarker) + `\s{0,8}\{\s{0,8}"format"\s{0,4}:\s{0,4}"offidia/(notes|encrypted)"`)

// Only map private uploads, never a live notebook that an operator might truncate.
// File-backed pages are reclaimable. No second copy of large strings on the Go heap.
func validateJSON(f *os.File, start, end int64) error {
	page := int64(os.Getpagesize())
	offset := start - start%page
	size := end - offset
	if int64(int(size)) != size {
		return invalid
	}
	data, err := syscall.Mmap(int(f.Fd()), offset, int(size), syscall.PROT_READ, syscall.MAP_PRIVATE)
	if err != nil {
		return err
	}
	defer syscall.Munmap(data)
	payload := data[start-offset:]
	if !utf8.Valid(payload) || !json.Valid(payload) {
		return invalid
	}
	return nil
}

// Keep enough overlap for a marker split across two reads. Payloads, including
// encrypted documents and base64 assets, are opaque and can have very long lines.
func inspect(upload *os.File, src io.Reader) (string, error) {
	h := sha256.New()
	var w io.Writer = h
	// Keep existing notebooks readable even if a newer validator rejects them.
	if upload != nil {
		w = io.MultiWriter(upload, h)
	}
	buf := make([]byte, 32768+256)
	found, closed := false, false
	keep := 0
	var total, start int64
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
					start = total - int64(len(block)) + int64(loc[0]+len(docMarker))
					block = block[loc[1]:]
				}
			}
			if found && !closed {
				if i := bytes.Index(block, []byte("</script>")); i >= 0 {
					if !bytes.HasSuffix(bytes.TrimSpace(block[:i]), []byte("}")) {
						return "", invalid
					}
					if upload != nil {
						end := total - int64(len(block)-i)
						if err := validateJSON(upload, start, end); err != nil {
							return "", err
						}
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
	f, err := os.CreateTemp(s.dir.Name(), uploadPrefix)
	if err != nil {
		return "", err
	}
	defer removeTemp(f.Name())
	tag, err := inspect(f, r)
	if err == nil {
		err = f.Sync()
	}
	info, statErr := f.Stat()
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if statErr != nil {
		return "", statErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if s.writeBlocked {
		return "", blocked
	}
	if match != "" {
		current, err := os.Lstat(s.path)
		if err != nil {
			return "", err
		}
		if err = s.check(current); err != nil {
			return "", err
		}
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
	} else if err = s.replace(f.Name(), tag, info); err != nil {
		return "", s.blockWrites(err)
	}
	// The new inode is visible even when the final durability barrier fails.
	s.tag, s.info = tag, info
	if err = s.dir.Sync(); err != nil {
		return "", s.blockWrites(err)
	}
	return tag, nil
}

func (s *store) replace(upload, tag string, info os.FileInfo) error {
	bak, next, old := s.path+backupSuffix, s.path+".next", s.path+".previous"
	exists, err := regular(bak)
	if err != nil {
		return err
	}
	if err = os.Link(s.path, next); err != nil {
		return err
	}
	defer removeTemp(next)
	if exists {
		if err = os.Link(bak, old); err != nil {
			return err
		}
	}
	if err = os.Rename(next, bak); err != nil {
		if exists {
			removeTemp(old)
		}
		return err
	}
	// Make the backup durable before the atomic replacement of the main file.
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
			s.tag, s.info = tag, info
			err = errors.Join(err, s.dir.Sync())
			return fmt.Errorf("committed but backup cleanup failed: %w", err)
		}
	}
	return nil
}
