package main

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPairHints(t *testing.T) {
	for _, a := range []string{"tcp://127.0.0.1:22000", "tcp://169.254.169.254:2222", "https://192.168.1.3:4443", "tcp://192.168.1.3:443", "tcp://localhost:22000", "tcp://192.168.1.3:22000/", "tcp://u@192.168.1.2:3000", "tcp://8.8.8.8:65535", "tcp://0.0.0.0:22000"} {
		if _, _, err := parseInvite("lumasync://pair?id=example&addr="+url.QueryEscape(a), false); err == nil {
			t.Errorf("accepted %s", a)
		}
	}
	var s Server
	s.platform = "android"
	s.id = "TEST"
	s.local.listen = []string{"tcp://0.0.0.0:52171", "quic://0.0.0.0:52171"}
	s.consumeInput(strings.NewReader("{\"type\":\"wifi\",\"cidrs\":[\"172.18.1.25/22\"]}\n"))
	id, addrs, err := parseInvite(s.pairCode(), false)
	if err != nil || id != s.id || !slices.Equal(addrs, []string{"tcp://172.18.1.25:52171"}) {
		t.Fatal(id, addrs, err)
	}
	s.consumeInput(strings.NewReader("{\"type\":\"wifi\",\"cidrs\":[]}\n"))
	if strings.Contains(s.pairCode(), "addr=") {
		t.Fatal("stale address in QR")
	}
	id, addrs, err = parseInvite(" OLD-ID ", false)
	if id != "OLD-ID" || len(addrs) != 0 || err != nil {
		t.Fatal("legacy ID parsing")
	}
}
func TestDiscoveryMigration(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, "config.xml")
	b := []byte("<configuration><device id=\"test\"></device><options><localAnnouncePort>21027</localAnnouncePort><localAnnounceMCAddr>[ff12::8384]:21027</localAnnounceMCAddr><reconnectionIntervalS>20</reconnectionIntervalS></options></configuration>")
	if err := migrateDiscovery(home, b); err != nil {
		t.Fatal(err)
	}
	got, e := os.ReadFile(file)
	if e != nil || strings.Contains(string(got), "21027") || strings.Count(string(got), "21037") != 2 || !strings.Contains(string(got), "device id=\"test\"") {
		t.Fatal("unexpected discovery migration")
	}
	if err := migrateDiscovery(home, got); err != nil {
		t.Fatal(err)
	}
}
