package torrent

import (
	"net"
	"net/url"
	"slices"
	"strings"
)

// TrackerAuthorities returns the distinct hosts and ports declared by a torrent.
// Paths, query parameters and credentials are never included.
func (t *Torrent) TrackerAuthorities() []string {
	if t == nil {
		return nil
	}
	var authorities []string
	seen := make(map[string]bool)
	for _, raw := range t.AnnounceURLs {
		u, err := url.ParseRequestURI(raw)
		if err != nil || u.Scheme == "" || u.User != nil {
			continue
		}
		authority := trackerAuthority(u)
		if authority == "" || seen[authority] {
			continue
		}
		seen[authority] = true
		authorities = append(authorities, authority)
	}
	return authorities
}

// UsesTracker matches a complete authority from TrackerAuthorities.
func (t *Torrent) UsesTracker(authority string) bool {
	requested := &url.URL{Host: strings.TrimSpace(authority)}
	return slices.Contains(t.TrackerAuthorities(), trackerAuthority(requested))
}

func trackerAuthority(u *url.URL) string {
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return ""
	}
	if port := u.Port(); port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}
