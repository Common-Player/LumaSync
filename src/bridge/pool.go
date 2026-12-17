package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A common starting set matters when discovery AND the relay directory are
// blocked at one end. Only publicly listed server IDs, never user addresses.
// Source: https://relays.syncthing.net/endpoint, 2026-12-17. All nodes use
// Syncthing's pinned relay certificate validation, including on TCP 443.
//
//go:embed public-relays.txt
var initialPool string

const poolURL = "https://relays.syncthing.net/endpoint"

func publicRelays(raw []string) []string {
	var all []string
	for _, part := range raw {
		if !strings.HasPrefix(part, "relay://") {
			continue
		}
		addr, ok := externalAddress(part, false, true)
		if !ok || !(strings.Contains(addr, ":443/?id=") || strings.Contains(addr, ":22067/?id=")) {
			continue
		}
		all = append(all, addr)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

func downloadRelays(ctx context.Context) []string {
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DisableKeepAlives: true},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, poolURL, nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload struct{ Relays []struct{ URL string } }
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload) != nil {
		return nil
	}
	var raw []string
	for _, r := range payload.Relays {
		raw = append(raw, r.URL)
	}
	return publicRelays(raw)
}

func storePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".luma-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Keep directory traffic separate from the UI and the engine API. No device
// identifier, file metadata, credentials or feedback about selected nodes.
type relayDirectory struct {
	seeds, fresh []string
	results      chan []string
	retry        time.Time
}

func openDirectory(home string) relayDirectory {
	d := relayDirectory{seeds: publicRelays(strings.Fields(initialPool)), results: make(chan []string, 1)}
	path := filepath.Join(home, "public-relays.cache")
	if f, e := os.Stat(path); e == nil && f.Size() < 1<<20 && time.Since(f.ModTime()) < 7*24*time.Hour {
		if v, e := os.ReadFile(path); e == nil {
			d.fresh = publicRelays(strings.Fields(string(v)))
			d.retry = f.ModTime().Add(6 * time.Hour)
		}
	}
	return d
}

func (d *relayDirectory) refresh(ctx context.Context, home string, now time.Time) {
	select {
	case res := <-d.results:
		if len(res) > 0 {
			d.fresh = res
			d.retry = now.Add(6 * time.Hour)
			_ = storePrivate(filepath.Join(home, "public-relays.cache"), []byte(strings.Join(res, "\n")))
		}
	default:
	}
	if now.Before(d.retry) {
		return
	}
	d.retry = now.Add(20 * time.Minute)
	go func() {
		select {
		case d.results <- downloadRelays(ctx):
		case <-ctx.Done():
		}
	}()
}

// Both ends compute the same selection even if their outage started at
// different times. Two common slots alternate with a live directory slot.
// Each slot spans at least two one-minute relay reconnect intervals.
func (d *relayDirectory) candidate(me, peer string, now time.Time) string {
	if peer < me {
		me, peer = peer, me
	}
	digest := sha256.Sum256([]byte(me + "\n" + peer))
	slot := now.Unix() / 150
	pool := d.seeds
	n := slot - slot/3
	if slot%3 == 2 && len(d.fresh) > 0 || len(pool) == 0 {
		pool = d.fresh
		n = slot / 3
	}
	if len(pool) == 0 {
		return ""
	}
	var preferred, standard []string
	for _, a := range pool {
		if strings.Contains(a, ":443/?id=") {
			preferred = append(preferred, a)
		} else {
			standard = append(standard, a)
		}
	}
	if n%2 == 0 && len(preferred) > 0 {
		pool = preferred
	} else if len(standard) > 0 {
		pool = standard
	}
	idx := uint64(binary.BigEndian.Uint32(digest[:4])) + uint64(n/2)
	return pool[idx%uint64(len(pool))]
}
