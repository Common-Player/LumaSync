package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Only the app-private configuration is ever opened. Migrate both v0.1 defaults
// before the engine binds sockets so a stock Syncthing instance can coexist.
func migrateDiscovery(home string, b []byte) error {
	out := bytes.Replace(b, []byte("<localAnnouncePort>21027</localAnnouncePort>"), []byte("<localAnnouncePort>21037</localAnnouncePort>"), 1)
	out = bytes.Replace(out, []byte("<localAnnounceMCAddr>[ff12::8384]:21027</localAnnounceMCAddr>"), []byte("<localAnnounceMCAddr>[ff12::8384]:21037</localAnnounceMCAddr>"), 1)
	out = bytes.Replace(out, []byte("<reconnectionIntervalS>20</reconnectionIntervalS>"), []byte("<reconnectionIntervalS>5</reconnectionIntervalS>"), 1)
	// A first handshake while awaiting consent can be rejected immediately.
	// Bound the default retry delay for relayed connections on all three platforms.
	out = bytes.Replace(out, []byte("<relayReconnectIntervalM>10</relayReconnectIntervalM>"), []byte("<relayReconnectIntervalM>1</relayReconnectIntervalM>"), 1)
	if bytes.Equal(out, b) {
		return nil
	}
	tmp, err := os.CreateTemp(home, "discovery-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(out)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(home, "config.xml"))
}

type Discovery map[string]struct{ Addresses []string }
type localInfo struct {
	mu                            sync.RWMutex
	wifi                          []string
	observed                      Discovery
	last                          time.Time
	external                      []string
	allRelays, preferred, managed []string
	recovery                      map[string]string
	reported                      time.Time
	recent                        []pairSnapshot
	listen                        []string
}

func (s *Server) consumeInput(r io.Reader) {
	in := bufio.NewScanner(r)
	for in.Scan() {
		if s.platform != "android" {
			continue
		}
		var x struct {
			Type  string
			CIDRs []string
		}
		if json.Unmarshal(in.Bytes(), &x) != nil || x.Type != "wifi" {
			continue
		}
		s.local.mu.Lock()
		s.local.wifi = x.CIDRs
		s.local.mu.Unlock()
	}
}
func (s *Server) netAddrs() []string {
	if s.platform == "android" {
		s.local.mu.RLock()
		defer s.local.mu.RUnlock()
		return slices.Clone(s.local.wifi)
	}
	var out []string
	list, _ := net.Interfaces()
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		ips, _ := i.Addrs()
		for _, ip := range ips {
			out = append(out, ip.String())
		}
	}
	return out
}

// Only use literal private IPv4 TCP endpoints, never hostnames, credentials,
// redirects, local APIs or URI fragments. Loopback is for isolated tests only.
func pairAddress(raw string, loopback bool) (string, bool) {
	if !strings.HasPrefix(raw, "tcp://") {
		return "", false
	}
	ap, e := netip.ParseAddrPort(strings.TrimPrefix(raw, "tcp://"))
	if e != nil || ap.Port() < 1024 || !ap.Addr().Is4() {
		return "", false
	}
	ip := ap.Addr()
	if loopback {
		if !ip.IsLoopback() {
			return "", false
		}
	} else if !ip.IsPrivate() {
		return "", false
	}
	return "tcp://" + ap.String(), true
}
func (s *Server) loopbackOnly() bool {
	if len(s.local.listen) == 0 {
		return false
	}
	for _, a := range s.local.listen {
		u, e := url.Parse(a)
		if e != nil {
			return false
		}
		ip, e := netip.ParseAddr(u.Hostname())
		if e != nil || !ip.IsLoopback() {
			return false
		}
	}
	return true
}
func (s *Server) localRoutes() []string {
	var filtered []string
	var addrs []string
	for _, endpoint := range s.local.listen {
		if endpoint == "default" {
			endpoint = "tcp://0.0.0.0:22000"
		}
		if !strings.HasPrefix(endpoint, "tcp://") {
			continue
		}
		host, port, e := net.SplitHostPort(strings.TrimPrefix(endpoint, "tcp://"))
		if e != nil {
			continue
		}
		if host != "" && host != "0.0.0.0" && host != "::" {
			addrs = append(addrs, endpoint)
			continue
		}
		for _, a := range s.netAddrs() {
			prefix, e := netip.ParsePrefix(a)
			if e != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() {
				continue
			}
			addrs = append(addrs, "tcp://"+net.JoinHostPort(prefix.Addr().String(), port))
		}
	}
	sort.Strings(addrs)
	for _, a := range slices.Compact(addrs) {
		if addr, ok := pairAddress(a, s.loopbackOnly()); ok && len(filtered) < maxLAN {
			filtered = append(filtered, addr)
		}
	}
	return filtered
}
func (s *Server) discoverCache() Discovery {
	s.local.mu.RLock()
	defer s.local.mu.RUnlock()
	if time.Since(s.local.last) > 90*time.Second {
		return nil
	}
	return s.local.observed
}
func (s *Server) pollDiscovery(ctx context.Context) {
	for {
		var d Discovery
		if s.get("system/discovery", &d) == nil {
			s.local.mu.Lock()
			s.local.observed = d
			s.local.last = time.Now()
			s.local.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
func (s *Server) hints(id string) []string {
	var out []string
	for _, a := range s.discoverCache()[id].Addresses {
		if addr, ok := pairAddress(a, s.loopbackOnly()); ok && !slices.Contains(out, addr) && len(out) < 4 {
			out = append(out, addr)
		}
	}
	return out
}

type pairDevice struct {
	Device
	Addresses []string
	Paused    bool
}

func (s *Server) connected(id string) bool {
	var st struct {
		Connections map[string]struct{ Connected bool }
	}
	return s.get("system/connections", &st) == nil && st.Connections[id].Connected
}
func (s *Server) applyPeer(method, path, id string, body Obj) error {
	e := s.call(method, path, body, nil)
	if e == nil {
		return nil
	}
	// An external discovery timeout can delay the commit acknowledgement even
	// when the configuration already contains the requested peer.
	var d pairDevice
	if s.get("config/devices/"+url.PathEscape(id), &d) == nil && d.ID == id && slices.Equal(d.Addresses, body["addresses"].([]string)) {
		return nil
	}
	return e
}
func (s *Server) pairDevice(a Action, name string, cfg Config) (any, error) {
	raw, hints, err := parseInvite(a.ID, s.loopbackOnly())
	if err != nil {
		return nil, err
	}
	var dev struct{ ID string }
	if len(raw) < 50 || len(raw) > 80 || s.get("svc/deviceid?id="+url.QueryEscape(raw), &dev) != nil || len(dev.ID) != 63 {
		return nil, errors.New("设备 ID 不正确，请粘贴完整 ID 或重新扫码")
	}
	id := dev.ID
	if id == s.id {
		return nil, errors.New("这是本机的 ID，请使用另一台设备的 ID")
	}
	exists := slices.ContainsFunc(cfg.Devices, func(d Device) bool { return d.ID == id })
	if a.Action == "acceptDevice" {
		var pending map[string]struct{ Name, Address string }
		if err := s.get("cluster/pending/devices", &pending); err != nil {
			return nil, err
		}
		d, ok := pending[id]
		if !ok || raw != a.ID {
			return nil, errors.New("邀请已处理或已失效，请刷新")
		}
		if route := findRelay(s.activeRelays(), d.Address, s.loopbackOnly()); route != "" {
			hints = append(s.hints(id), route)
		}
		name = strings.TrimSpace(d.Name)
		if len([]rune(name)) > 100 {
			name = string([]rune(name)[:100])
		}
	}
	if a.Action == "retry" && !exists {
		return nil, errors.New("设备已移除")
	}
	if len(hints) == 0 {
		hints = s.hints(id)
	}
	path := "/rest/config/devices/" + url.PathEscape(id)
	if exists {
		var d pairDevice
		if err := s.get("config/devices/"+url.PathEscape(id), &d); err != nil {
			return nil, err
		}
		if d.Paused {
			return nil, errors.New("设备已暂停")
		}
		online := s.connected(id)
		if online && (a.Action != "addDevice" || len(hints) == 0) {
			return Obj{"connected": true}, nil
		}
		hints = mergeRoutes(hints, d.Addresses, s.loopbackOnly())
		if online && slices.Contains(d.Addresses, "dynamic") {
			hints = append(hints, "dynamic")
		}
		if len(hints) > 0 && !slices.Equal(hints, d.Addresses) {
			if e := s.applyPeer("PATCH", path, id, Obj{"addresses": hints}); e != nil {
				return nil, e
			}
		} else if a.Action == "retry" && !online {
			// Only target an existing disconnected peer. Never pause the whole service.
			var check struct {
				Connections map[string]liveConnection
			}
			if s.get("system/connections", &check) != nil || check.Connections[id].Connected {
				return nil, nil
			}
			q := "?device=" + url.QueryEscape(id)
			_ = s.call("POST", "/rest/system/pause"+q, nil, nil)
			if e := s.call("POST", "/rest/system/resume"+q, nil, nil); e != nil {
				if e = s.call("PATCH", path, Obj{"paused": false}, nil); e != nil {
					return nil, e
				}
			}
		}
		return nil, nil
	}
	if name == "" {
		name = "设备 " + id[:7]
	}
	// A local route has priority. Syncthing 2.2 resolves all 'dynamic' sources
	// synchronously even if a known TCP address came first. Defer these lookups
	// to the fallback loop so a blocked public discovery server cannot stall pairing.
	if len(hints) == 0 {
		hints = []string{"dynamic"}
	}
	err = s.applyPeer("POST", "/rest/config/devices", id, Obj{"deviceID": id, "name": name, "addresses": hints, "autoAcceptFolders": false, "introducer": false})
	if err == nil && a.Action == "acceptDevice" {
		for _, route := range hints {
			if strings.HasPrefix(route, "relay://") {
				s.rememberRelay(route)
				break
			}
		}
	}
	return nil, err
}

// Restore dynamic discovery for persisted direct addresses if Wi-Fi changes,
// a device is offline or the process was interrupted during a pairing attempt.
// A successful, authenticated direct route stays fast on the next launch.
func (s *Server) watchRoutes(ctx context.Context) {
	offline := map[string]time.Time{}
	worker := newRecovery(s.home)
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			var peers []pairDevice
			var st struct {
				Connections map[string]liveConnection
			}
			if s.get("config/devices", &peers) != nil || s.get("system/connections", &st) != nil {
				continue
			}
			worker.step(ctx, s, now, peers, st.Connections)
			for _, p := range peers {
				conn := st.Connections[p.ID]
				relayed := conn.Connected && strings.HasPrefix(conn.Type, "relay-")
				if p.ID == s.id || p.Paused || (conn.Connected && !relayed) || slices.Contains(p.Addresses, "dynamic") {
					delete(offline, p.ID)
					continue
				}
				direct := len(p.Addresses) > 0
				for _, a := range p.Addresses {
					if _, ok := routeAddress(a, s.loopbackOnly()); !ok {
						direct = false
					}
				}
				if !direct {
					continue
				}
				if _, ok := offline[p.ID]; !ok {
					offline[p.ID] = now
					continue
				}
				if now.Sub(offline[p.ID]) < 15*time.Second {
					continue
				}
				if !s.lock.TryLock() {
					continue
				}
				var live pairDevice
				if s.get("config/devices/"+url.PathEscape(p.ID), &live) == nil && !live.Paused && slices.Equal(live.Addresses, p.Addresses) && (relayed || !s.connected(p.ID)) {
					// Keep the original local address available for routed Wi-Fi networks.
					_ = s.applyPeer("PATCH", "/rest/config/devices/"+url.PathEscape(p.ID), p.ID, Obj{"addresses": append(slices.Clone(p.Addresses), "dynamic")})
				}
				s.lock.Unlock()
				delete(offline, p.ID)
			}
		}
	}
}
func (s *Server) notifyInvites(ctx context.Context) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	last := ""
	for {
		var d map[string]Device
		var f map[string]Invitation
		if s.get("cluster/pending/devices", &d) == nil && s.get("cluster/pending/folders", &f) == nil {
			var keys []string
			for id := range d {
				keys = append(keys, "D"+id)
			}
			for id, v := range f {
				for from := range v.OfferedBy {
					keys = append(keys, "F"+id+":"+from)
				}
			}
			sort.Strings(keys)
			stamp := strconv.Itoa(len(keys)) + "|" + strings.Join(keys, "|")
			if stamp != last {
				fmt.Printf("{\"type\":\"invites\",\"count\":%d}\n", len(keys))
				last = stamp
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
