package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
)

type config struct {
	anonymous      bool
	user, password [32]byte
	limit          int64
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv("OFFIDIA_" + key); ok {
		return v
	}
	return fallback
}

func configure() (config, error) {
	var c config
	size := env("MAX_SIZE", "128MiB")
	n, err := strconv.ParseUint(strings.TrimSuffix(size, "MiB"), 10, 43)
	if err != nil || !strings.HasSuffix(size, "MiB") || n<<20 < uint64(len(seed)) {
		return c, errors.New("OFFIDIA_MAX_SIZE must be whole MiB large enough for the embedded document")
	}
	c.limit = int64(n << 20)
	switch env("AUTH", "basic") {
	case "none":
		c.anonymous = true
		return c, nil
	case "basic":
	default:
		return c, errors.New("OFFIDIA_AUTH must be basic or none")
	}
	user := env("USERNAME", "admin")
	if user == "" || strings.ContainsAny(user, ":\r\n") {
		return c, errors.New("invalid OFFIDIA_USERNAME")
	}
	b, err := os.ReadFile(env("PASSWORD_FILE", "/run/secrets/offidia-password"))
	pass := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if err != nil || strings.TrimSpace(pass) == "" || strings.ContainsAny(pass, "\r\n") {
		return c, errors.New("OFFIDIA_PASSWORD_FILE must contain a readable, nonempty single-line secret")
	}
	c.user = sha256.Sum256([]byte(user))
	c.password = sha256.Sum256([]byte(pass))
	return c, nil
}

func (c config) authorized(r *http.Request) bool {
	if c.anonymous {
		return true
	}
	u, p, ok := r.BasicAuth()
	user, pass := sha256.Sum256([]byte(u)), sha256.Sum256([]byte(p))
	return ok && subtle.ConstantTimeCompare(user[:], c.user[:])&subtle.ConstantTimeCompare(pass[:], c.password[:]) == 1
}
