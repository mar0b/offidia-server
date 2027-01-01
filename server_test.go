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
	return &server{config: config{anonymous: true, limit: 128 << 20}, data: fresh(t), uploads: make(chan struct{}, 2)}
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
		{400, sample, []string{"If-Match", tag, "Content-Range", "bytes 0-127/4096"}},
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
	t.Setenv("OFFIDIA_ALLOWED_HOSTS", "offidia.lan")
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
		t.Fatal("embedded offidia version does not match main.go")
	}
	if fmt.Sprintf("%x  offidia.html\n", sha256.Sum256(seed)) != string(read(t, "offidia.sha256")) {
		t.Fatal("embedded release checksum")
	}
}

func TestAnonymousHosts(t *testing.T) {
	t.Setenv("OFFIDIA_AUTH", "none")
	t.Setenv("OFFIDIA_MAX_SIZE", "128MiB")
	for _, list := range []string{"", "offidia.lan", " oFfIdIa.LAN , notes.home.arpa , OFFIDIA.lan "} {
		t.Setenv("OFFIDIA_ALLOWED_HOSTS", list)
		c, err := configure()
		if err != nil {
			t.Fatal(err)
		}
		multiple := strings.Contains(list, ",")
		if multiple && len(c.allowedHosts) != 2 {
			t.Fatal("duplicate host")
		}
		for host, want := range map[string]bool{
			"localhost": true, "LOCALHOST:8080": true, "127.0.0.1": true, "192.168.1.10:8080": true,
			"::1": true, "[::1]": true, "[::1]:8080": true, "[2001:db8::1]:443": true,
			"offidia.lan": list != "", "OFFIDIA.LAN": list != "", "offidia.lan:443": list != "", "offidia.lan:8443": list != "",
			"notes.home.arpa": multiple, "": false, "test.offidia.lan": false, "offidia.lan.example.com": false,
			"other.lan": false, "offidia.lan:": false, "offidia.lan:0": false, "offidia.lan:65536": false,
			"offidia.lan:https": false, "offidia.lan:443:80": false, "[offidia.lan]:443": false,
			"user@offidia.lan": false, "[::1]:bad": false, "[127.0.0.1]": false,
		} {
			if c.allowedHost(host) != want {
				t.Errorf("list %q host %q: want allowed=%t", list, host, want)
			}
		}
	}
	for _, bad := range []string{"*", "*.lan", "offidia.lan:443", "https://offidia.lan", "offidia.lan/path", "user@host", "a..b", "a, ,b", "a,", "-test", "a-", "a b", "a_b", "host.", "[::1]", "büro.lan", strings.Repeat("a", 64), strings.Repeat("abc.", 63) + "xx"} {
		t.Setenv("OFFIDIA_ALLOWED_HOSTS", bad)
		if _, err := configure(); err == nil || !strings.Contains(err.Error(), "OFFIDIA_ALLOWED_HOSTS") {
			t.Errorf("invalid host %q: %v", bad, err)
		}
	}
}

func TestAnonymousProxy(t *testing.T) {
	t.Setenv("OFFIDIA_AUTH", "none")
	t.Setenv("OFFIDIA_MAX_SIZE", "128MiB")
	t.Setenv("OFFIDIA_ALLOWED_HOSTS", "offidia.lan,notes.home.arpa")
	c, err := configure()
	if err != nil {
		t.Fatal(err)
	}
	a := app(t)
	a.config = c
	send := func(method, path, host, origin, site, tag string, want int) http.Header {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(sample))
		r.Host = host
		r.Header.Set("X-Forwarded-Host", "offidia.lan")
		r.Header.Set("Forwarded", "host=offidia.lan;proto=https")
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		if tag != "" {
			r.Header.Set("If-Match", tag)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s host=%q origin=%q site=%q: got %d want %d", method, path, host, origin, site, w.Code, want)
		}
		return w.Header()
	}
	const host, origin, site = "offidia.lan", "https://offidia.lan", "same-origin"
	send("GET", "/healthz", "other.lan", origin, site, "", 200)
	send("GET", "/", host, origin, site, "", 302)
	for _, method := range []string{"GET", "HEAD", "OPTIONS", "PUT"} {
		send(method, url, "other.lan", origin, site, "", 403)
	}
	tag := send("GET", url, host, origin, site, "", 200).Get("ETag")
	if tag == "" || send("HEAD", url, host, origin, site, "", 200).Get("ETag") != tag {
		t.Fatal("missing or inconsistent ETag")
	}
	if send("OPTIONS", url, host, origin, site, "", 204).Get("DAV") == "" {
		t.Fatal("DAV detection failed")
	}
	send("PUT", url, host, "https://other.lan", site, tag, 403)
	send("PUT", url, host, "https://notes.home.arpa", site, tag, 403)
	send("PUT", url, host, origin, "same-site", tag, 403)
	send("PUT", url, host, origin+":8443", site, tag, 403)
	send("PUT", url, host+":8443", origin, site, tag, 403)
	next := send("PUT", url, host, origin, site, tag, 204).Get("ETag")
	send("PUT", url, host, origin, site, tag, 412)
	send("PUT", url, host+":8443", origin+":8443", site, next, 204)
}

// Native mobile sync reads the full shell before a conditional upload.
func TestMobileSync(t *testing.T) {
	a := app(t)
	first := a.request("GET", url, "")
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" || strings.HasPrefix(tag, "W/") {
		t.Fatal("no strong ETag")
	}
	if a.request("GET", url, "", "If-None-Match", tag).Code != 304 {
		t.Fatal("unchanged document downloaded")
	}
	current := a.request("GET", url, "", "Cache-Control", "no-cache")
	updated := strings.Replace(current.Body.String(), "</html>", "<!-- sync --></html>", 1)
	put := a.request("PUT", url, updated, "If-Match", current.Header().Get("ETag"), "Content-Type", "text/html; charset=utf-8")
	next := put.Header().Get("ETag")
	if put.Code != 204 || next == tag || next == "" {
		t.Fatal("missing updated ETag")
	}
	if a.request("PUT", url, first.Body.String(), "If-Match", tag).Code != 412 {
		t.Fatal("stale upload accepted")
	}
	sync := a.request("GET", url, "", "If-None-Match", tag)
	if sync.Code != 200 || sync.Header().Get("ETag") != next || sync.Body.String() != updated {
		t.Fatal("mobile refresh lost content")
	}
}

func TestValidators(t *testing.T) {
	a := app(t)
	tag := a.data.tag
	for _, tc := range []struct {
		method, header, value string
		status                int
	}{
		{"GET", "If-Match", `"other", ` + tag, 200},
		{"HEAD", "If-Match", "W/" + tag, 412},
		{"HEAD", "If-None-Match", `"other", W/` + tag, 304},
		{"PUT", "If-Match", tag + `, "other"`, 412},
	} {
		t.Run(tc.method+" "+tc.header+" "+tc.value, func(t *testing.T) {
			if w := a.request(tc.method, url, sample, tc.header, tc.value); w.Code != tc.status {
				t.Fatal(w.Code)
			}
		})
	}
	if w := a.request("PUT", url, sample, "If-Match", tag, "If-None-Match", "W/"+tag); w.Code != 412 {
		t.Fatal(w.Code)
	}
	if w := a.request("PUT", url, sample, "If-Match", tag, "If-None-Match", `"other"`); w.Code != 204 {
		t.Fatal(w.Code)
	}
}

func TestOriginAuthorities(t *testing.T) {
	for _, tc := range []struct {
		origin, host string
		want         bool
	}{
		{"https://Example.org", "example.org:443", true},
		{"http://example.org:80", "example.org", true},
		{"https://[::1]:443", "[::1]", true},
		{"https://example.org", "example.org:80", false},
		{"https://example.org:8080", "example.org", false},
		{"https://example.org/", "example.org", false},
		{"https://user@example.org", "example.org", false},
		{"null", "example.org", false},
	} {
		if sameOrigin(tc.origin, tc.host) != tc.want {
			t.Errorf("%s vs %s", tc.origin, tc.host)
		}
	}
}

func TestSecretLimits(t *testing.T) {
	t.Setenv("OFFIDIA_AUTH", "basic")
	p := t.TempDir() + "/secret"
	if err := os.WriteFile(p, make([]byte, 4097), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{p, "/dev/null", t.TempDir()} {
		t.Setenv("OFFIDIA_PASSWORD_FILE", path)
		if _, err := configure(); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}
