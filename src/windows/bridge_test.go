package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestHandshake(t *testing.T) {
	base, err := handshake("http://127.0.0.1:63984/sample-token/\r\n")
	if err != nil || !allowed(base, base.String()+"v1/state?x=y") {
		t.Fatal(err)
	}
	for _, v := range []string{"ERROR 无法启动", "http://127.0.0.1:1/", "http://127.0.0.1/a/", "file:///tmp/x/", "https://example.com:145/a/", "http://127.0.0.1:70000/x/", "http://127.0.0.1@example.org:99/a/"} {
		if _, err := handshake(v); err == nil {
			t.Errorf("accepted %q", v)
		}
	}
	for _, v := range []string{"file:///tmp/a", "https://127.0.0.1:63984/", "http://127.0.0.1:63983/", "http://127.0.0.1:63984@example.org/path", "http://example.org:63984/"} {
		if allowed(base, v) {
			t.Errorf("unexpected navigation to %q", v)
		}
	}
}

func TestChild(t *testing.T) {
	f := os.Getenv("LUMASYNC_TEST_MARKER")
	if f == "" {
		return
	}
	fmt.Println("http://127.0.0.1:61521/test-session/")
	_, _ = io.Copy(io.Discard, os.Stdin)
	if err := os.WriteFile(f, []byte("EOF"), 0600); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestLifecycle(t *testing.T) {
	name := filepath.Join(t.TempDir(), "关闭服务 有空格.txt")
	cmd := exec.Command(os.Args[0], "-test.run=^TestChild$")
	cmd.Env = append(os.Environ(), "LUMASYNC_TEST_MARKER="+name)
	s, err := launch(cmd, func() {})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-s.ready:
		if res.err != nil {
			t.Fatal(res.err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timeout")
	}
	s.stop()
	if b, err := os.ReadFile(name); err != nil || string(b) != "EOF" {
		t.Fatal("child did not shut down cleanly", err)
	}
}
