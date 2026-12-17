package main

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const testRelayID = "ITZRNXE-YNROGBZ-HXTH5P7-VK5NYE5-QHRQGE2-7JQ6VNJ-KZUEDIU-5PPR5AM"
const testRelay = "relay://9.9.9.9:22067/?id=" + testRelayID

func TestSharedPairSnapshot(t *testing.T) {
	s := Server{platform: "android", id: testRelayID}
	s.local.listen = []string{"default"}
	s.consumeInput(strings.NewReader("{\"type\":\"wifi\",\"cidrs\":[\"10.0.0.5/24\"]}\n"))
	first := s.snapshot()
	s.updateExternal(listenerStatuses{
		"tcp://0.0.0.0:22000":                           {WANAddresses: []string{"tcp://0.0.0.0:22000", "tcp://8.8.8.8:22000", "tcp://127.0.0.1:8080"}},
		"quic://0.0.0.0:22000":                          {WANAddresses: []string{"quic://[2606:4700:4700::1111]:34228", "quic://8.8.8.8:22000"}},
		"dynamic+https://relays.syncthing.net/endpoint": {WANAddresses: []string{testRelay + "&providedBy=something", testRelay}},
		"relay://unused":                                {Error: "failed", WANAddresses: []string{strings.Replace(testRelay, "9.9.9.9", "8.8.8.8", 1)}},
	}, time.Now())
	current := s.snapshot()
	if current.Routes.LAN != 1 || current.Routes.WAN != 3 || current.Routes.Relay != 1 || current.Version == first.Version {
		t.Fatalf("counts: %+v", current.Routes)
	}
	id, addrs, err := parseInvite(current.Code, false)
	if err != nil || id != s.id || len(addrs) != 5 || !slices.Contains(addrs, testRelay) || strings.Contains(current.Code, "providedBy") {
		t.Errorf("failed to parse own links: %v %v", err, addrs)
	}
	if s.snapshotCode(first.Version) != first.Code || s.snapshotCode(current.Version) != current.Code || s.snapshotCode("bogus") != "" {
		t.Error("QR out of sync")
	}
	for _, broken := range []string{current.Code[:len(current.Code)-1], strings.Replace(current.Code, "8.8.8.8", "1.1.1.1", 1), current.Code + "&v=3", current.Code + "#payload", current.Code + "&token=x"} {
		if _, _, err := parseInvite(broken, false); err == nil {
			t.Error("invalid link accepted")
		}
	}
	s.updateExternal(listenerStatuses{"relay": {WANAddresses: []string{testRelay}}}, time.Now().Add(-2*time.Minute))
	if s.snapshot().Routes.Relay != 0 {
		t.Error("expired relay in QR")
	}
}
func TestRelayAndWANPolicy(t *testing.T) {
	for _, bad := range []string{"tcp://127.0.0.1:22000", "tcp://169.254.169.254:5000", "quic://[fc00::1]:3000", "tcp://[::ffff:127.0.0.1]:22000", "tcp://100.64.1.2:3030", "tcp://[::1]:22000", "tcp://0.0.0.0:22000", "tcp://192.0.2.1:4000", "http://9.9.9.9:22000", "tcp://9.9.9.9:443", "quic://example.com:22000", testRelay + "&token=secret", testRelay + "&id=" + testRelayID, testRelay + "#", testRelay + "/", strings.Replace(testRelay, "9.9.9.9", "user@9.9.9.9", 1), strings.Replace(testRelay, "9.9.9.9", "192.168.1.3", 1), strings.Replace(testRelay, "ITZ", "ITA", 1), "relay://1.1.1.1:22067/"} {
		if _, ok := externalAddress(bad, false, false); ok {
			t.Errorf("unsafe route %s", bad)
		}
	}
	if _, ok := externalAddress(strings.Replace(testRelay, "22067", "443", 1), false, false); !ok {
		t.Error("relay TLS port not supported")
	}
	if _, _, err := parseInvite("lumasync://pair?addr="+url.QueryEscape(testRelay)+"&id="+testRelayID, false); err == nil {
		t.Error("v2 must reject added relay")
	}
	if _, _, err := parseInvite("lumasync://pair?addr=tcp%3A%2F%2F10.1.1.1%3A22000&id="+testRelayID, false); err != nil {
		t.Error("v2 must work")
	}
}

func TestExistingRouteRetention(t *testing.T) {
	old := []string{"tcp://192.168.1.33:22000", "quic://9.9.9.9:55123", testRelay, "dynamic"}
	lan := []string{"tcp://10.0.0.2:22000"}
	got := mergeRoutes(lan, old, false)
	if !slices.Equal(got, []string{lan[0], old[1], testRelay}) {
		t.Fatalf("lost existing routes after address update: %q", got)
	}
	if !slices.Equal(mergeRoutes(nil, old, false), old[:3]) {
		t.Error("retry lost addresses")
	}
	if r := findRelay(old, "9.9.9.9:22067", false); r != testRelay {
		t.Error("no relay callback")
	}
	if r := findRelay(old, "9.9.9.9:22000", false); r != "" {
		t.Error("used arbitrary inbound endpoint as relay")
	}
	if r := findRelay([]string{testRelay + "&token=private"}, "9.9.9.9:22067", false); r != "" {
		t.Error("private relay must not be re-exported")
	}
}
func TestInviteSizeLimit(t *testing.T) {
	s := Server{platform: "android", id: testRelayID}
	s.local.listen = []string{"default"}
	s.local.wifi = []string{"192.168.100.100/24", "192.168.100.101/24", "192.168.100.102/24", "192.168.100.103/24"}
	host := "[2606:4700:1111:2222:3333:4444:5555:6666]"
	s.local.reported = time.Now()
	s.local.external = []string{"quic://" + host + ":50000", "tcp://" + host + ":50001", "tcp://" + host + ":50002", "relay://" + host + ":40000/?id=" + testRelayID, "relay://" + host + ":40001/?id=" + testRelayID}
	shot := s.snapshot()
	_, rs, err := parseInvite(shot.Code, false)
	if err != nil || len(shot.Code) > maxInviteBytes || shot.Routes.LAN < 1 || shot.Routes.WAN < 1 || shot.Routes.Relay < 1 || len(rs) == 0 {
		t.Fatal(err, len(shot.Code), shot.Routes)
	}
}
