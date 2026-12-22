package policy

import (
	"fmt"
	"net"
	"net/url"
)

// IsLoopback reports whether rawURL points at this machine. An empty or
// unparseable URL is not loopback: classes with a fixed remote endpoint
// (cloudflare) leave the URL empty.
func IsLoopback(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return false
	}
	h := u.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// Warnings lists backends that are remote but not marked public_only: such a
// backend silently receives private prompts.
func (p Policy) Warnings() []string {
	var w []string
	for _, b := range p.Backends {
		if b.Class == "claude" || b.PublicOnly || IsLoopback(b.URL) {
			continue
		}
		w = append(w, fmt.Sprintf("backend %q is remote but not public_only: it receives private prompts", b.Name))
	}
	return w
}
