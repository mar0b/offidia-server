package main

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `<!DOCTYPE html><html><script type="application/offidia+json" id="offidia-doc">{"format":"offidia/notes"}</script></html>`

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fresh(t *testing.T) *store {
	t.Helper()
	s, err := initialize(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.dir.Close() })
	return s
}

func TestStart(t *testing.T) {
	s := fresh(t)
	dir := s.dir.Name()
	if !bytes.Equal(seed, read(t, s.path)) {
		t.Fatal("seed mismatch")
	}
	if _, err := initialize(dir); err == nil {
		t.Fatal("second writer")
	}
	tag, err := s.save(t.Context(), strings.NewReader(sample), s.tag)
	if err != nil {
		t.Fatal(err)
	}
	s.dir.Close()
	again, err := initialize(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.dir.Close()
	if again.tag != tag || string(read(t, s.path)) != sample {
		t.Fatal("changed on restart")
	}
}

func TestUnsafeStart(t *testing.T) {
	for _, name := range []string{document, document + ".bak", document + ".previous", document + ".next", ".upload-123"} {
		dir := t.TempDir()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := initialize(dir); err == nil || string(read(t, p)) != "broken" {
			t.Fatal(name)
		}
	}
	dir := t.TempDir()
	if err := os.Symlink("/dev/null", filepath.Join(dir, document)); err != nil {
		t.Fatal(err)
	}
	if _, err := initialize(dir); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can bypass permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	if _, err := initialize(dir); err == nil {
		t.Fatal("read-only directory accepted")
	}
}

func TestBackupAndRollback(t *testing.T) {
	s := fresh(t)
	for range 2 {
		if _, err := s.save(t.Context(), strings.NewReader(sample), s.tag); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.replace(s.path+".missing", "bad", nil); err == nil {
		t.Fatal("rename succeeded")
	}
	if !bytes.Equal(seed, read(t, s.path+".bak")) || string(read(t, s.path)) != sample {
		t.Fatal("rollback failed")
	}
	if err := os.Mkdir(s.path+".next", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(t.Context(), bytes.NewReader(seed), s.tag); err == nil {
		t.Fatal("expected storage failure")
	}
	if !bytes.Equal(seed, read(t, s.path+".bak")) || string(read(t, s.path)) != sample {
		t.Fatal("data loss")
	}
}

func TestInterrupted(t *testing.T) {
	s := fresh(t)
	r, w := io.Pipe()
	go func() { io.WriteString(w, sample); w.CloseWithError(io.ErrUnexpectedEOF) }()
	if _, err := s.save(t.Context(), r, s.tag); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.dir.Name())
	if err != nil || len(entries) != 1 || !bytes.Equal(seed, read(t, s.path)) {
		t.Fatal("partial save")
	}
}

func TestChunkBoundaries(t *testing.T) {
	doc := strings.Replace(sample, "<html>", "<html><script></script>", 1)
	for i := range len(doc) {
		r := io.MultiReader(strings.NewReader(doc[:i]), strings.NewReader(doc[i:]))
		if _, err := inspect(nil, r); err != nil {
			t.Fatalf("split at %d: %v", i, err)
		}
	}
}

// Mirror an offline restore. The replacement must not share the backup inode.
func TestOfflineRestore(t *testing.T) {
	s := fresh(t)
	dir := s.dir.Name()
	original := s.tag
	if _, err := s.save(t.Context(), strings.NewReader(sample), s.tag); err != nil {
		t.Fatal(err)
	}
	if err := s.dir.Close(); err != nil {
		t.Fatal(err)
	}
	bak := s.path + ".bak"
	restored := s.path + ".restore"
	if err := os.WriteFile(restored, read(t, bak), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(restored, s.path); err != nil {
		t.Fatal(err)
	}
	again, err := initialize(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.dir.Close()
	if again.tag != original || !bytes.Equal(seed, read(t, s.path)) || !bytes.Equal(seed, read(t, bak)) {
		t.Fatal("restore changed document or backup")
	}
	if _, err = again.save(t.Context(), strings.NewReader(sample), again.tag); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(seed, read(t, bak)) {
		t.Fatal("restored version missing from backup")
	}
}

func TestExternalChange(t *testing.T) {
	for _, mode := range []string{"rename", "in-place"} {
		t.Run(mode, func(t *testing.T) {
			a := app(t)
			path := a.data.path
			tag := a.data.tag
			dest := path
			if mode == "rename" {
				dest += ".restore"
			}
			if err := os.WriteFile(dest, []byte(sample), 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "rename" {
				if err := os.Rename(dest, path); err != nil {
					t.Fatal(err)
				}
			}
			if w := a.request("PUT", url, string(seed), "If-Match", tag); w.Code != 409 {
				t.Fatal(w.Code)
			}
			if w := a.request("GET", url, ""); w.Code != 409 || w.Header().Get("ETag") != "" {
				t.Fatal("stale validator")
			}
			if string(read(t, path)) != sample {
				t.Fatal("external change lost")
			}
		})
	}
}

func TestBlockAfterBackupFailure(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	s := fresh(t)
	next := s.path + ".next"
	if err := os.Mkdir(next, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(t.Context(), strings.NewReader(sample), s.tag); err == nil {
		t.Fatal("backup error expected")
	}
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(t.Context(), strings.NewReader(sample), s.tag); !errors.Is(err, blocked) {
		t.Fatal(err)
	}
	if !bytes.Equal(seed, read(t, s.path)) {
		t.Fatal("document lost")
	}
	if strings.Count(logs.String(), "writes disabled until restart") != 1 {
		t.Fatal(logs.String())
	}
}

func TestInvalidJSONPreservesNotebook(t *testing.T) {
	a := app(t)
	if w := a.request("PUT", url, sample, "If-Match", a.data.tag); w.Code != 204 {
		t.Fatal(w.Code)
	}
	tag := a.data.tag
	for _, format := range []string{"notes", "encrypted"} {
		for _, suffix := range []string{`,"pages":[}`, `,"data":"\q"}`, `} {}`, ",\"text\":\"\xff\"}"} {
			doc := strings.Replace(sample, `notes"}`, format+`"`+suffix, 1)
			if w := a.request("PUT", url, doc, "If-Match", tag); w.Code != 422 {
				t.Fatalf("%q: %d", doc, w.Code)
			}
		}
	}
	if a.data.tag != tag || string(read(t, a.data.path)) != sample || !bytes.Equal(read(t, a.data.path+".bak"), seed) {
		t.Fatal("rejected upload changed stored state")
	}
	if files, err := os.ReadDir(a.data.dir.Name()); err != nil || len(files) != 2 {
		t.Fatal("unexpected files", files, err)
	}
}

func TestUploadBoundaries(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "upload")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc := strings.Replace(sample, "<html>", "<html>"+strings.Repeat(" ", 32760), 1)
	doc = strings.Replace(doc, `notes"}`, `notes","text":"`+strings.Repeat("x", 70000)+`"}`, 1)
	for _, marker := range []string{docMarker, "</script>"} {
		for i := range len(marker) {
			if _, err := f.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			split := strings.Index(doc, marker) + i
			r := io.MultiReader(strings.NewReader(doc[:split]), strings.NewReader(doc[split:]))
			if _, err := inspect(f, r); err != nil {
				t.Fatalf("split at %d: %v", split, err)
			}
		}
	}
}
