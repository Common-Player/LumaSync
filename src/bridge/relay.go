package main

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A pending address is the endpoint of the inbound connection. It is not
// generally a listener. Use it only to identify a relay we already know.
func findRelay(candidates []string, endpoint string, local bool) string {
	for _, a := range candidates {
		if !strings.HasPrefix(a, "relay://") {
			continue
		}
		addr, ok := externalAddress(a, local, false)
		if !ok {
			continue
		}
		u, _ := url.Parse(addr)
		if u.Host == endpoint {
			return addr
		}
	}
	return ""
}

// Keep a proven route available when the public relay pool or global discovery
// is offline after a restart. Never turn the mere act of scanning a QR into
// registration on a third-party relay. Preserve existing listeners and settings.
func (s *Server) rememberRelay(addr string) {
	if addr == "" || !strings.HasPrefix(addr, "relay://") {
		return
	}
	if _, ok := externalAddress(addr, s.loopbackOnly(), false); !ok {
		return
	}
	var o struct {
		ListenAddresses []string
		RelaysEnabled   bool
	}
	if s.get("config/options", &o) != nil || !o.RelaysEnabled || len(o.ListenAddresses) == 0 {
		return
	}
	s.local.mu.RLock()
	managed := slices.Clone(s.local.managed)
	s.local.mu.RUnlock()
	count := 0
	for _, a := range o.ListenAddresses {
		if strings.HasPrefix(a, "relay://") {
			if !slices.Contains(managed, a) {
				count++
			}
			u, err := url.Parse(a)
			if err == nil && strings.HasPrefix(addr, "relay://"+u.Host+"/") {
				return
			}
		}
	}
	const maxRememberedListeners = 2
	if count >= maxRememberedListeners {
		return
	}
	_ = s.call("PATCH", "/rest/config/options", Obj{"listenAddresses": append(o.ListenAddresses, addr)}, nil)
}

// A relay handshake may end immediately while the recipient is still deciding.
// Join its authenticated relay so the recipient can call back on confirmation,
// without needing a second invitation or waiting out the engine's retry delay.
func (s *Server) relayCallbacks(ctx context.Context) {
	since := 0
	for ctx.Err() == nil {
		var events []struct {
			ID   int
			Data struct{ ID, Type, Addr string }
		}
		if s.get("events?events=DeviceConnected&timeout=3&since="+strconv.Itoa(since), &events) != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		for _, ev := range events {
			since = max(since, ev.ID)
			if ev.Data.Type != "relay-client" || len(ev.Data.ID) != 63 {
				continue
			}
			s.lock.Lock()
			var d pairDevice
			if s.get("config/devices/"+url.PathEscape(ev.Data.ID), &d) == nil && d.ID == ev.Data.ID && !d.Paused {
				s.rememberRelay(findRelay(d.Addresses, ev.Data.Addr, s.loopbackOnly()))
			}
			s.lock.Unlock()
		}
	}
}

// Old bare IDs, local discovery and 0.2 LAN-only codes must not erase a
// manually configured relay or an existing WAN route.
func mergeRoutes(hints, stored []string, local bool) []string {
	out := slices.Clone(hints)
	has := countRoutes(hints, local)
	for _, old := range stored {
		if old == "dynamic" || slices.Contains(out, old) {
			continue
		}
		if _, ok := routeAddress(old, local); ok {
			c := countRoutes([]string{old}, local)
			if c.LAN > 0 && has.LAN > 0 || c.WAN > 0 && has.WAN > 0 || c.Relay > 0 && has.Relay > 0 {
				continue
			}
		}
		out = append(out, old)
	}
	return out
}
