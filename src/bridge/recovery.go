package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type liveConnection struct {
	Connected     bool
	Type, Address string
	Secondary     []struct{ Address string }
}

func occupied(conns map[string]liveConnection) map[string]bool {
	used := map[string]bool{}
	for _, c := range conns {
		if !c.Connected {
			continue
		}
		used[c.Address] = true
		for _, other := range c.Secondary {
			used[other.Address] = true
		}
	}
	return used
}

func pairOrder(a, b string, now time.Time) [32]byte {
	if b < a {
		a, b = b, a
	}
	return sha256.Sum256([]byte(a + "\n" + b + "\n" + strconv.FormatInt(now.Unix()/150, 10)))
}

type routeOptions struct {
	ListenAddresses []string
	RelaysEnabled   bool
}

// Only entries explicitly added by this worker may be garbage-collected.
// A relay that carried an authenticated session stays available across restarts.
type routeBook struct {
	Added  map[string][]string
	Good   map[string]string
	Direct map[string]string
}
type recoveryWorker struct {
	file      string
	book      routeBook
	directory relayDirectory
	down      map[string]time.Time
	next      time.Time
	retiring  map[string]time.Time
}

func newRecovery(home string) *recoveryWorker {
	r := &recoveryWorker{retiring: make(map[string]time.Time), file: filepath.Join(home, "recovery-v1.json"), down: make(map[string]time.Time), directory: openDirectory(home)}
	if data, err := os.ReadFile(r.file); err == nil {
		var b routeBook
		if json.Unmarshal(data, &b) == nil && b.Added != nil && b.Good != nil {
			r.book = b
		}
	}
	if r.book.Added == nil {
		r.book = routeBook{Added: map[string][]string{}, Good: map[string]string{}}
	}
	if r.book.Direct == nil {
		r.book.Direct = map[string]string{}
	}
	return r
}
func (r *recoveryWorker) save() bool {
	data, err := json.Marshal(r.book)
	return err == nil && storePrivate(r.file, data) == nil
}

func (s *Server) recoveryState() map[string]string {
	s.local.mu.RLock()
	defer s.local.mu.RUnlock()
	return maps.Clone(s.local.recovery)
}

func permittedPool(o routeOptions) bool {
	return o.RelaysEnabled && (slices.Contains(o.ListenAddresses, "default") || slices.Contains(o.ListenAddresses, "dynamic+"+poolURL))
}

func unique(dst []string, addr string) []string {
	if addr != "" && !slices.Contains(dst, addr) {
		dst = append(dst, addr)
	}
	return dst
}

func (s *Server) activeRelays() []string {
	s.local.mu.RLock()
	defer s.local.mu.RUnlock()
	if time.Since(s.local.reported) > 60*time.Second {
		return nil
	}
	return slices.Clone(s.local.allRelays)
}

// The discovery cache contains both local and global results. Treat literal
// addresses as hints only. Never use the ephemeral TCP source port of a peer.
func (s *Server) directHints(peer string) []string {
	var out []string
	for _, raw := range s.discoverCache()[peer].Addresses {
		if strings.HasPrefix(raw, "relay://") {
			continue
		}
		if a, ok := routeAddress(raw, false); ok {
			out = unique(out, a)
		}
		if len(out) >= 4 {
			break
		}
	}
	slices.Sort(out)
	return out
}

// Add and retire only worker-owned routes, leaving custom listeners,
// user-supplied addresses and the last authenticated path intact.
func (r *recoveryWorker) plan(id string, current, wanted []string, active map[string]bool) (next, owned []string) {
	for _, a := range current {
		if slices.Contains(r.book.Added[id], a) {
			valid, ok := routeAddress(a, false)
			if ok && valid == a {
				u, _ := url.Parse(a)
				if !slices.Contains(wanted, a) && !active[u.Host] {
					continue
				}
				owned = unique(owned, a)
			}
		}
		next = append(next, a)
	}
	for _, a := range wanted {
		if !slices.Contains(next, a) {
			next = append(next, a)
			owned = unique(owned, a)
		}
	}
	return
}

func (r *recoveryWorker) reconcile(s *Server, id string, current, wanted []string, active map[string]bool) {
	next, owned := r.plan(id, current, wanted, active)
	if slices.Equal(current, next) && slices.Equal(r.book.Added[id], owned) {
		return
	}
	if len(next) == 0 {
		return
	}
	if !s.lock.TryLock() {
		return
	}
	defer s.lock.Unlock()
	var live struct{ Connections map[string]liveConnection }
	if s.get("system/connections", &live) != nil {
		return
	}
	for endpoint := range occupied(live.Connections) {
		if !active[endpoint] {
			return
		}
	}
	var o routeOptions
	if s.get("config/options", &o) != nil || !permittedPool(o) {
		return
	}
	path, field := "/rest/config/options", "listenAddresses"
	if id == s.id {
		if !slices.Equal(current, o.ListenAddresses) {
			return
		}
	} else {
		devPath := "config/devices/" + url.PathEscape(id)
		var peer pairDevice
		if s.get(devPath, &peer) != nil || peer.ID != id || peer.Paused || !slices.Equal(peer.Addresses, current) {
			return
		}
		path, field = "/rest/"+devPath, "addresses"
	}
	// Write ownership before the engine update, since the engine can commit a
	// PATCH even when discovery blocks the acknowledgment past our timeout.
	before := r.book.Added[id]
	pending := slices.Clone(owned)
	for _, a := range before {
		if slices.Contains(current, a) {
			pending = unique(pending, a)
		}
	}
	r.book.Added[id] = pending
	if !r.save() {
		r.book.Added[id] = before
		return
	}
	if !slices.Equal(current, next) && s.call("PATCH", path, Obj{field: next}, nil) != nil {
		return
	}
	if len(owned) == 0 {
		delete(r.book.Added, id)
	} else {
		r.book.Added[id] = owned
	}
	r.save()
}

func (r *recoveryWorker) step(ctx context.Context, s *Server, now time.Time, peers []pairDevice, live map[string]liveConnection) {
	if s.loopbackOnly() || now.Before(r.next) {
		return
	}
	r.next = now.Add(6 * time.Second)
	var options routeOptions
	if s.get("config/options", &options) != nil {
		return
	}
	allowed := permittedPool(options)
	var stats map[string]struct{ LastSeen time.Time }
	if allowed && s.get("stats/device", &stats) != nil {
		return
	}
	active := occupied(live)
	seen := map[string]bool{s.id: true}
	labels := map[string]string{}
	wanted := map[string][]string{}
	var eligible, preferred []string
	changed := false
	reported := s.activeRelays()
	for _, p := range peers {
		seen[p.ID] = true
		if p.ID == s.id || p.Paused {
			delete(r.down, p.ID)
			continue
		}
		c := live[p.ID]
		if c.Connected {
			delete(r.down, p.ID)
			if strings.HasPrefix(c.Type, "relay-") {
				labels[p.ID] = "direct"
				// Only pin an endpoint authenticated by Syncthing, matched against a
				// known, sanitized listener or the peer's configured relay ID.
				route := findRelay(p.Addresses, c.Address, false)
				if c.Type == "relay-server" || route == "" {
					if a := findRelay(reported, c.Address, false); a != "" {
						route = a
					}
				}
				if route != "" && allowed {
					preferred = unique(preferred, route)
					if route != r.book.Good[p.ID] {
						r.book.Good[p.ID] = route
						changed = true
					}
				}
			}
		} else {
			if r.down[p.ID].IsZero() {
				r.down[p.ID] = now
			}
			labels[p.ID] = "retrying"
			// Peer must have been authenticated before. Never publish an unconfirmed
			// device to a new relay or try a different route for a paused peer.
			if allowed && stats[p.ID].LastSeen.Unix() > 0 && now.Sub(r.down[p.ID]) >= 30*time.Second {
				eligible = append(eligible, p.ID)
			}
		}
		if !allowed {
			continue
		}
		if a, ok := externalAddress(r.book.Good[p.ID], false, false); ok && strings.HasPrefix(a, "relay://") {
			wanted[p.ID] = unique(wanted[p.ID], a)
			wanted[s.id] = unique(wanted[s.id], a)
		}
		if labels[p.ID] == "direct" || (!c.Connected && now.Sub(r.down[p.ID]) >= 15*time.Second) {
			for _, a := range s.directHints(p.ID) {
				wanted[p.ID] = unique(wanted[p.ID], a)
			}
		}
		// The remote port is a listening port only on an outbound session.
		// Retain this authenticated endpoint through a later inbound connection.
		if c.Connected && (c.Type == "tcp-client" || c.Type == "quic-client") {
			raw := strings.TrimSuffix(c.Type, "-client") + "://" + c.Address
			if a, ok := routeAddress(raw, false); ok && a != r.book.Direct[p.ID] {
				r.book.Direct[p.ID] = a
				changed = true
			}
		}
		if a, ok := routeAddress(r.book.Direct[p.ID], false); ok && !strings.HasPrefix(a, "relay://") {
			wanted[p.ID] = unique(wanted[p.ID], a)
		}
	}
	for id := range r.book.Direct {
		if !seen[id] {
			delete(r.book.Direct, id)
			changed = true
		}
	}
	for id := range r.down {
		if !seen[id] {
			delete(r.down, id)
		}
	}
	for id := range r.book.Good {
		if !seen[id] {
			delete(r.book.Good, id)
			changed = true
		}
	}
	for id := range r.book.Added {
		if !seen[id] {
			delete(r.book.Added, id)
			changed = true
		}
	}
	if changed {
		r.save()
	}
	if len(eligible) > 0 {
		r.directory.refresh(ctx, s.home, now)
		// Rank by the pair, not by each endpoint's local device order.
		slices.SortFunc(eligible, func(x, y string) int {
			a, b := pairOrder(s.id, x, now), pairOrder(s.id, y, now)
			return bytes.Compare(a[:], b[:])
		})
		for _, id := range eligible[:min(len(eligible), 2)] {
			a := r.directory.candidate(s.id, id, now)
			if a == "" {
				continue
			}
			labels[id] = "relay"
			wanted[s.id] = unique(wanted[s.id], a)
			wanted[id] = unique(wanted[id], a)
		}
	}
	// A listener can be receiving an invitation just as the slot rolls over.
	// Let a handshake finish, and do not remove an active primary or secondary.
	for a := range r.retiring {
		if !slices.Contains(options.ListenAddresses, a) {
			delete(r.retiring, a)
		}
	}
	for _, a := range r.book.Added[s.id] {
		if slices.Contains(wanted[s.id], a) {
			delete(r.retiring, a)
			continue
		}
		if r.retiring[a].IsZero() {
			r.retiring[a] = now.Add(45 * time.Second)
		}
		if now.Before(r.retiring[a]) && slices.Contains(options.ListenAddresses, a) {
			wanted[s.id] = unique(wanted[s.id], a)
		}
	}
	s.local.mu.Lock()
	s.local.managed = slices.Clone(r.book.Added[s.id])
	s.local.recovery = labels
	s.local.preferred = preferred
	s.local.mu.Unlock()
	if !allowed {
		return
	}
	r.reconcile(s, s.id, options.ListenAddresses, wanted[s.id], active)
	s.local.mu.Lock()
	s.local.managed = slices.Clone(r.book.Added[s.id])
	s.local.mu.Unlock()
	for _, p := range peers {
		if p.ID != s.id && !p.Paused {
			r.reconcile(s, p.ID, p.Addresses, wanted[p.ID], active)
		}
	}
}
