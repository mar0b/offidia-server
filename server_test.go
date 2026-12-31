package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func app(t *testing.T) *server {
	return &server{config{anonymous: true, limit: 128 << 20}, fresh(t), make(chan struct{}, 2)}
}

func (a *server) request(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

const url = "/offidia.html"

func TestRoutes(t *testing.T) {
	a := app(t)
	for _, tc := range []struct {
		method, path  string
		code          int
		header, value string
	}{
		{"GET", "/", 302, "Location", url}, {"GET", "/healthz", 200, "", ""}, {"HEAD", "/healthz", 200, "", ""},
		{"PUT", "/healthz", 405, "Allow", "GET, HEAD"}, {"HEAD", "/", 405, "Allow", "GET"},
		{"GET", url + ".bak", 404, "", ""}, {"GET", "/.upload-123", 404, "", ""}, {"GET", "/%6fffidia.html", 404, "", ""},
		{"PROPFIND", url, 405, "Allow", "GET, HEAD, OPTIONS, PUT"}, {"OPTIONS", url, 204, "DAV", "1"},
	} {
		w := a.request(tc.method, tc.path, "")
		if w.Code != tc.code || w.Header().Get(tc.header) != tc.value || w.Body.Len() != 0 {
			t.Errorf("%+v: %d", tc, w.Code)
		}
	}
	get, head := a.request("GET", url, ""), a.request("HEAD", url, "")
	if get.Code != 200 || head.Code != 200 || get.Body.String() != string(seed) || head.Body.Len() != 0 {
		t.Fatal("GET/HEAD")
	}
	for k, v := range map[string]string{"Content-Length": strconv.Itoa(len(seed)), "ETag": fmt.Sprintf(`"%x"`, sha256.Sum256(seed)), "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer", "X-Robots-Tag": "noindex, nofollow", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": ""} {
		if get.Header().Get(k) != v || head.Header().Get(k) != v {
			t.Error(k)
		}
	}
	if a.request("GET", url, "", "If-None-Match", "W/"+a.data.tag).Code != 304 {
		t.Fatal("conditional GET")
	}
}

func TestPut(t *testing.T) {
	a := app(t)
	tag := a.data.tag
	for _, tc := range []struct {
		code int
		body string
		h    []string
	}{
		{428, sample, nil}, {412, sample, []string{"If-Match", "*"}}, {412, sample, []string{"If-Match", "bogus"}},
		{412, sample, []string{"If-Match", tag, "If-Match", tag}}, {412, sample, []string{"If-None-Match", "*"}},
		{403, sample, []string{"If-Match", tag, "Origin", "https://evil.example"}},
		{422, "", []string{"If-Match", tag}}, {422, "broken", []string{"If-Match", tag}},
	} {
		if w := a.request("PUT", url, tc.body, tc.h...); w.Code != tc.code {
			t.Errorf("%v got %d", tc, w.Code)
		}
	}
	a.limit = 32
	if a.request("PUT", url, sample, "If-Match", tag).Code != 413 {
		t.Fatal("size")
	}
	r := httptest.NewRequest("PUT", "http://localhost"+url, strings.NewReader(sample))
	r.ContentLength = -1
	r.Header.Set("If-Match", tag)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal("stream size")
	}
	if a.data.tag != tag {
		t.Fatal("changed")
	}
	a.limit = 1 << 20
	encrypted := strings.Replace(sample, "offidia/notes", "offidia/encrypted", 1)
	w = a.request("PUT", url, encrypted, "If-Match", tag)
	if w.Code != 204 || w.Header().Get("ETag") != a.data.tag || a.request("GET", url, "").Body.String() != encrypted {
		t.Fatal("opaque envelope")
	}
	if a.request("PUT", url, sample, "If-Match", tag).Code != 412 {
		t.Fatal("stale")
	}
}

func TestConcurrent(t *testing.T) {
	a := app(t)
	tag := a.data.tag
	results := make(chan int, 2)
	for _, v := range []string{"a", "b"} {
		go func() {
			results <- a.request("PUT", url, strings.Replace(sample, "</html>", v+"</html>", 1), "If-Match", tag).Code
		}()
	}
	x, y := <-results, <-results
	if min(x, y) != 204 || max(x, y) != 412 {
		t.Fatal(x, y)
	}
	var group sync.WaitGroup
	group.Go(func() {
		for i := range 30 {
			w := a.request("PUT", url, strings.Replace(sample, "</html>", strconv.Itoa(i)+"</html>", 1), "If-Match", a.data.tag)
			if w.Code != 204 {
				t.Error(w.Code)
			}
		}
	})
	for range 100 {
		w := a.request("GET", url, "")
		if w.Header().Get("ETag") != fmt.Sprintf(`"%x"`, sha256.Sum256(w.Body.Bytes())) || w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
			t.Fatal("torn read")
		}
	}
	group.Wait()
}

func TestAuth(t *testing.T) {
	t.Setenv("OFFIDIA_AUTH", "basic")
	t.Setenv("OFFIDIA_USERNAME", "test")
	t.Setenv("OFFIDIA_MAX_SIZE", "128MiB")
	p := t.TempDir() + "/secret"
	t.Setenv("OFFIDIA_PASSWORD_FILE", p)
	for _, v := range []string{"", "\n", "test-pass\n"} {
		if _, err := configure(); err == nil {
			t.Fatal("missing or empty password accepted")
		}
		if err := os.WriteFile(p, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := app(t)
	var err error
	a.config, err = configure()
	if err != nil {
		t.Fatal(err)
	}
	if a.request("GET", "/healthz", "").Code != 200 || a.request("GET", url, "").Code != 401 || a.request("PUT", url, sample).Code != 401 {
		t.Fatal("auth")
	}
	r := httptest.NewRequest(http.MethodHead, url, nil)
	r.SetBasicAuth("test", "test-pass")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	t.Setenv("OFFIDIA_AUTH", "none")
	a.config, err = configure()
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("DNS host accepted")
	}
	t.Setenv("OFFIDIA_MAX_SIZE", "-1MiB")
	if _, err = configure(); err == nil {
		t.Fatal("bad limit")
	}
}

func TestUploadLimit(t *testing.T) {
	a := app(t)
	a.uploads <- struct{}{}
	a.uploads <- struct{}{}
	if a.request("PUT", url, sample, "If-Match", a.data.tag).Code != 503 {
		t.Fatal("too many uploads")
	}
}

func TestEmbeddedRelease(t *testing.T) {
	if !strings.Contains(string(seed), "const APP_VERSION = '"+upstream+"'\n") {
		t.Fatal("embedded Offidia version does not match main.go")
	}
	if fmt.Sprintf("%x  offidia.html\n", sha256.Sum256(seed)) != string(read(t, "offidia.sha256")) {
		t.Fatal("embedded release checksum")
	}
}
