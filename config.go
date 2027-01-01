package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
)

type config struct {
	anonymous      bool
	allowedHosts   map[string]bool
	user, password [32]byte
	limit          int64
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv("OFFIDIA_" + key); ok {
		return v
	}
	return fallback
}

// Accept ASCII DNS labels only. No DNS lookups, suffix matching or wildcards.
func validHostname(name string) bool {
	if len(name) > 253 {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func configure() (config, error) {
	var c config
	size := env("MAX_SIZE", "128MiB")
	n, err := strconv.ParseUint(strings.TrimSuffix(size, "MiB"), 10, 43)
	if err != nil || !strings.HasSuffix(size, "MiB") || n<<20 < uint64(len(seed)) {
		return c, fmt.Errorf("OFFIDIA_MAX_SIZE must be whole MiB, at least %dMiB for this template", (len(seed)+(1<<20)-1)>>20)
	}
	c.limit = int64(n << 20)
	switch env("AUTH", "basic") {
	case "none":
		c.anonymous = true
		if list := strings.TrimSpace(env("ALLOWED_HOSTS", "")); list != "" {
			c.allowedHosts = make(map[string]bool)
			for i, entry := range strings.Split(list, ",") {
				name := strings.TrimSpace(entry)
				if !validHostname(name) {
					return c, fmt.Errorf("OFFIDIA_ALLOWED_HOSTS entry %d must be an ASCII hostname without a port, path or wildcard", i+1)
				}
				c.allowedHosts[strings.ToLower(name)] = true
			}
		}
		return c, nil
	case "basic":
	default:
		return c, errors.New("OFFIDIA_AUTH must be basic or none")
	}
	user := env("USERNAME", "admin")
	if user == "" || strings.ContainsAny(user, ":\r\n") {
		return c, errors.New("invalid OFFIDIA_USERNAME")
	}
	password, err := loadPassword(env("PASSWORD_FILE", "/run/secrets/offidia-password"))
	if err != nil {
		return c, err
	}
	c.user = sha256.Sum256([]byte(user))
	c.password = password
	return c, nil
}

func loadPassword(path string) ([32]byte, error) {
	// Nonblocking open prevents startup hanging on a misconfigured FIFO.
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return [32]byte{}, errors.New("cannot open OFFIDIA_PASSWORD_FILE; check the secret mount and permissions")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return [32]byte{}, errors.New("OFFIDIA_PASSWORD_FILE must point to a regular file")
	}
	const maxSecret = 4096
	b, err := io.ReadAll(io.LimitReader(file, maxSecret+1))
	if err != nil || len(b) > maxSecret {
		return [32]byte{}, errors.New("OFFIDIA_PASSWORD_FILE must be readable and at most 4096 bytes")
	}
	pass := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if strings.TrimSpace(pass) == "" || strings.ContainsAny(pass, "\r\n") {
		return [32]byte{}, errors.New("OFFIDIA_PASSWORD_FILE must contain a readable, nonempty single-line secret")
	}
	return sha256.Sum256([]byte(pass)), nil
}

func (c config) authorized(r *http.Request) bool {
	if c.anonymous {
		return true
	}
	u, p, ok := r.BasicAuth()
	user, pass := sha256.Sum256([]byte(u)), sha256.Sum256([]byte(p))
	return ok && subtle.ConstantTimeCompare(user[:], c.user[:])&subtle.ConstantTimeCompare(pass[:], c.password[:]) == 1
}
