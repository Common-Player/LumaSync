package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	maxLAN         = 4
	maxWAN         = 3
	maxRelays      = 2
	maxInviteBytes = 768
)

type routeCounts struct {
	LAN   int `json:"lan"`
	WAN   int `json:"wan"`
	Relay int `json:"relay"`
}
type pairSnapshot struct {
	Code, Version string
	Routes        routeCounts
}
type listenerStatuses map[string]struct {
	WANAddresses []string
	Error        string
}

// These are app-to-app hints, never an instruction to fetch an arbitrary URL.
// Reject non-routable, documentation, transition and benchmarking prefixes.
var excludedWAN = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicIP(a netip.Addr) bool {
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.Is4In6() || a.Zone() != "" {
		return false
	}
	if a.Is6() && a.As16()[0]>>5 != 1 {
		return false
	}
	for _, p := range excludedWAN {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Syncthing's printed base32 IDs have four groups of 13 digits plus a
// check digit. The engine authenticates the actual certificate on connection.
func validRelayID(id string) bool {
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	if len(id) != 63 {
		return false
	}
	for i := 7; i < len(id); i += 8 {
		if id[i] != '-' {
			return false
		}
	}
	raw := strings.ReplaceAll(id, "-", "")
	if len(raw) != 56 {
		return false
	}
	for pos := 0; pos < 56; pos += 14 {
		sum := 0
		for i := 0; i < 13; i++ {
			v := strings.IndexByte(abc, raw[pos+i])
			if v < 0 {
				return false
			}
			v *= 1 + i%2
			sum += v/32 + v%32
		}
		if raw[pos+13] != abc[(32-sum%32)%32] {
			return false
		}
	}
	return true
}

// Engine pool URLs may have operator metadata. Never export tokens, private
// relay URLs or query parameters other than a verified relay ID.
func externalAddress(raw string, local, fromEngine bool) (string, bool) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "# \r\n\t") {
		return "", false
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return "", false
	}
	host, query, hasQuery := strings.Cut(rest, "?")
	switch scheme {
	case "tcp", "quic":
		if hasQuery {
			return "", false
		}
	case "relay":
		if !hasQuery {
			return "", false
		}
		host = strings.TrimSuffix(host, "/")
	default:
		return "", false
	}
	ap, err := netip.ParseAddrPort(host)
	if err != nil || ap.Addr().Zone() != "" || ap.Addr().Is4In6() || ap.Port() == 0 {
		return "", false
	}
	if ap.Port() < 1024 && !(scheme == "relay" && ap.Port() == 443) {
		return "", false
	}
	if local {
		if !ap.Addr().IsLoopback() {
			return "", false
		}
	} else if !publicIP(ap.Addr()) {
		return "", false
	}
	out := scheme + "://" + ap.String()
	if scheme == "relay" {
		args, e := url.ParseQuery(query)
		if e != nil || len(args["id"]) != 1 || !validRelayID(args.Get("id")) {
			return "", false
		}
		for k := range args {
			if k == "id" {
				continue
			}
			if !fromEngine || strings.EqualFold(k, "token") {
				return "", false
			}
		}
		out += "/?id=" + args.Get("id")
	}
	if !fromEngine && out != raw {
		return "", false
	}
	return out, true
}

func routeAddress(raw string, local bool) (string, bool) {
	if v, ok := pairAddress(raw, local); ok {
		return v, true
	}
	return externalAddress(raw, local, false)
}
func (s *Server) updateExternal(items listenerStatuses, now time.Time) {
	var ips, relays []string
	local := s.loopbackOnly()
	for _, v := range items {
		if v.Error != "" {
			continue
		}
		for _, raw := range v.WANAddresses {
			a, ok := externalAddress(raw, local, true)
			if !ok {
				continue
			}
			if strings.HasPrefix(a, "relay://") {
				relays = append(relays, a)
			} else if !local {
				ips = append(ips, a)
			}
		}
	}
	sort.Strings(ips)
	ips = slices.Compact(ips)
	sort.Strings(relays)
	relays = slices.Compact(relays)
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	// Keep the choice consistent when the engine returns map entries in a new order.
	slices.SortStableFunc(relays, func(a, b string) int {
		if pa, pb := slices.Contains(s.local.preferred, a), slices.Contains(s.local.preferred, b); pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		pa, pb := slices.Contains(s.local.listen, a), slices.Contains(s.local.listen, b)
		if pa == pb {
			return 0
		}
		if pa {
			return -1
		}
		return 1
	})
	s.local.allRelays = slices.Clone(relays)
	s.local.external = append(slices.Clone(ips[:min(len(ips), maxWAN)]), relays[:min(len(relays), maxRelays)]...)
	s.local.reported = now
}
func (s *Server) outside() []string {
	s.local.mu.RLock()
	defer s.local.mu.RUnlock()
	if time.Since(s.local.reported) > 60*time.Second {
		return nil
	}
	return slices.Clone(s.local.external)
}
func (s *Server) pollExternal(ctx context.Context) {
	for {
		var st struct{ ConnectionServiceStatus listenerStatuses }
		if s.get("system/status", &st) == nil {
			s.updateExternal(st.ConnectionServiceStatus, time.Now())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
func fingerprint(code string) string {
	d := sha256.Sum256([]byte(code))
	return hex.EncodeToString(d[:8])
}

// A copying/truncation check only. Peer authentication is always done by the
// engine. Put the identity first so the pairing ID is easy to recognize.
func encodeInvite(id string, routes []string) string {
	base := "lumasync://pair?id=" + url.QueryEscape(id) + "&v=3"
	for _, a := range routes {
		base += "&addr=" + url.QueryEscape(a)
	}
	return base + "&check=" + fingerprint(base)
}
func countRoutes(addrs []string, local bool) routeCounts {
	var c routeCounts
	for _, a := range addrs {
		if strings.HasPrefix(a, "relay://") {
			c.Relay++
		} else if _, ok := pairAddress(a, local); ok {
			c.LAN++
		} else {
			c.WAN++
		}
	}
	return c
}
func (s *Server) snapshot() pairSnapshot {
	lan, out := s.localRoutes(), s.outside()
	addrs := append(lan, out...)
	code := encodeInvite(s.id, addrs)
	// Trim surplus candidates first, retaining a relay and a local route.
	for len(code) > maxInviteBytes && len(addrs) > 1 {
		counts := countRoutes(addrs, s.loopbackOnly())
		i := 0
		switch {
		case counts.Relay > 1:
			i = len(addrs) - 1
		case counts.LAN > 1:
			i = counts.LAN - 1
		case counts.WAN > 0:
			i = counts.LAN + counts.WAN - 1
		}
		addrs = slices.Delete(addrs, i, i+1)
		code = encodeInvite(s.id, addrs)
	}
	shot := pairSnapshot{Code: code, Version: fingerprint(code), Routes: countRoutes(addrs, s.loopbackOnly())}
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	if len(s.local.recent) == 0 || s.local.recent[0].Code != shot.Code {
		s.local.recent = append([]pairSnapshot{shot}, s.local.recent[:min(3, len(s.local.recent))]...)
	}
	return shot
}
func (s *Server) pairCode() string { return s.snapshot().Code }
func (s *Server) snapshotCode(v string) string {
	if v == "" {
		return s.pairCode()
	}
	s.local.mu.RLock()
	defer s.local.mu.RUnlock()
	for _, p := range s.local.recent {
		if p.Version == v {
			return p.Code
		}
	}
	return ""
}

func parseInvite(raw string, local bool) (string, []string, error) {
	raw = strings.TrimSpace(raw)
	bad := errors.New("配对 ID 不完整或包含无效地址，请重新复制或扫码")
	if len(raw) == 0 || len(raw) > maxInviteBytes {
		return "", nil, bad
	}
	if !strings.Contains(raw, ":") {
		return raw, nil, nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "lumasync" || u.Host != "pair" || u.User != nil || u.Path != "" || strings.Contains(raw, "#") {
		return "", nil, bad
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil || len(q["id"]) != 1 || q.Get("id") == "" || len(q["addr"]) > maxLAN+maxWAN+maxRelays {
		return "", nil, bad
	}
	v3 := q.Has("v")
	if v3 {
		if q.Get("v") != "3" || encodeInvite(q.Get("id"), q["addr"]) != raw {
			return "", nil, bad
		}
	} else {
		for k := range q {
			if k != "id" && k != "addr" {
				return "", nil, bad
			}
		}
		if len(q["addr"]) > maxLAN {
			return "", nil, bad
		}
	}
	var addrs []string
	for _, a := range q["addr"] {
		check := pairAddress
		if v3 {
			check = routeAddress
		}
		addr, ok := check(a, local)
		if !ok {
			return "", nil, bad
		}
		if !slices.Contains(addrs, addr) {
			addrs = append(addrs, addr)
		}
	}
	c := countRoutes(addrs, local)
	if c.LAN > maxLAN || c.WAN > maxWAN || c.Relay > maxRelays {
		return "", nil, bad
	}
	return q.Get("id"), addrs, nil
}
