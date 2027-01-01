package main

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

type server struct {
	config
	data        *store
	uploads     chan struct{}
	hostWarning sync.Once
}

func (c config) allowedHost(host string) bool {
	// Only strip a validated port here. PUT still compares the original authority.
	if strings.Contains(host, ":") && net.ParseIP(host) == nil {
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			return net.ParseIP(host[1:len(host)-1]) != nil
		}
		name, port, err := net.SplitHostPort(host)
		if err != nil || (strings.HasPrefix(host, "[") && !strings.Contains(name, ":")) {
			return false
		}
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
		host = name
	}
	if net.ParseIP(host) != nil {
		return true
	}
	return validHostname(host) && (strings.EqualFold(host, "localhost") || c.allowedHosts[strings.ToLower(host)])
}

func (a *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	path := r.URL.EscapedPath()
	allow := ""
	switch path {
	case "/healthz":
		allow = "GET, HEAD"
	case "/":
		allow = "GET"
	case "/offidia.html":
		allow = "GET, HEAD, OPTIONS, PUT"
	default:
		w.WriteHeader(404)
		return
	}
	if !strings.Contains(", "+allow+", ", ", "+r.Method+", ") {
		h.Set("Allow", allow)
		w.WriteHeader(405)
		return
	}
	if path == "/healthz" {
		w.WriteHeader(200)
		return
	}
	if a.anonymous && !a.allowedHost(r.Host) {
		a.hostWarning.Do(func() {
			slog.Warn("anonymous request rejected: check Host and OFFIDIA_ALLOWED_HOSTS; further host warnings suppressed")
		})
		w.WriteHeader(403)
		return
	}
	if r.Method == "OPTIONS" {
		h.Set("Allow", allow)
		h.Set("DAV", "1")
		w.WriteHeader(204)
		return
	}
	if !a.authorized(r) {
		slog.Warn("authentication failed")
		h.Set("WWW-Authenticate", `Basic realm="offidia", charset="UTF-8"`)
		w.WriteHeader(401)
		return
	}
	if path == "/" {
		h.Set("Location", "/offidia.html")
		w.WriteHeader(302)
		return
	}
	if r.Method == "PUT" {
		a.put(w, r)
		return
	}
	f, info, tag, err := a.data.snapshot()
	if err != nil {
		failure(w, err)
		return
	}
	defer f.Close()
	h.Set("ETag", tag)
	h.Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	h.Set("Content-Type", "text/html; charset=utf-8")
	if m := r.Header.Get("If-Match"); m != "" && m != "*" && m != tag {
		w.WriteHeader(412)
		return
	}
	for _, line := range r.Header.Values("If-None-Match") {
		for _, v := range strings.Split(line, ",") {
			v = strings.TrimSpace(v)
			if v == "*" || strings.TrimPrefix(v, "W/") == tag {
				w.WriteHeader(304)
				return
			}
		}
	}
	h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	if r.Method == "GET" {
		if _, err = io.Copy(w, f); err != nil {
			slog.Warn("document transfer interrupted")
		}
	}
}

func (a *server) put(w http.ResponseWriter, r *http.Request) {
	origins := r.Header.Values("Origin")
	site := r.Header.Get("Sec-Fetch-Site")
	foreign := len(origins) == 1 && origins[0] != "https://"+r.Host && origins[0] != "http://"+r.Host
	if len(origins) > 1 || foreign || (site != "" && site != "same-origin") {
		w.WriteHeader(403)
		return
	}
	if len(r.Header.Values("Content-Range")) != 0 {
		w.WriteHeader(400)
		return
	}
	matches := r.Header.Values("If-Match")
	if len(r.Header.Values("If-None-Match")) > 0 {
		w.WriteHeader(412)
		return
	}
	if len(matches) == 0 {
		w.WriteHeader(428)
		return
	}
	// Reject stale clients before streaming. save checks again at commit.
	a.data.mu.Lock()
	current := a.data.tag
	a.data.mu.Unlock()
	if len(matches) != 1 || matches[0] != current {
		failure(w, stale)
		return
	}
	if r.ContentLength > a.limit {
		w.WriteHeader(413)
		return
	}
	select {
	case a.uploads <- struct{}{}:
		defer func() { <-a.uploads }()
	default:
		w.WriteHeader(503)
		return
	}
	body := http.MaxBytesReader(w, r.Body, a.limit)
	tag, err := a.data.save(r.Context(), body, matches[0])
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("ETag", tag)
	w.WriteHeader(204)
}

func failure(w http.ResponseWriter, err error) {
	var large *http.MaxBytesError
	switch {
	case errors.Is(err, changed), errors.Is(err, blocked):
		slog.Error("storage conflict", "error", err)
		w.WriteHeader(409)
	case errors.Is(err, stale):
		slog.Warn("version conflict")
		w.WriteHeader(412)
	case errors.As(err, &large):
		w.WriteHeader(413)
	case errors.Is(err, invalid):
		w.WriteHeader(422)
	case errors.Is(err, io.ErrUnexpectedEOF):
		w.WriteHeader(400)
	default:
		slog.Error("storage or transfer failure", "error", err)
		if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
			w.WriteHeader(507)
		} else {
			w.WriteHeader(500)
		}
	}
}
