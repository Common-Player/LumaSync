package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// All bridge URLs are process-local capabilities. They never go to logs,
// shortcuts, the registry or the autostart command.
func handshake(line string) (*url.URL, error) {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "ERROR") {
		return nil, errors.New(strings.TrimSpace(strings.TrimPrefix(line, "ERROR")))
	}
	u, err := url.Parse(line)
	if err == nil && u.Scheme == "http" && u.User == nil && u.Hostname() == "127.0.0.1" &&
		u.RawQuery == "" && u.Fragment == "" && strings.HasSuffix(u.Path, "/") && len(u.Path) > 2 {
		if p, err := strconv.ParseUint(u.Port(), 10, 16); err == nil && p > 0 {
			return u, nil
		}
	}
	return nil, errors.New("未收到有效的本机服务地址，请重新打开轻同步。")
}

func allowed(base *url.URL, target string) bool {
	u, err := url.Parse(target)
	return err == nil && base != nil && u.User == nil &&
		u.Scheme == base.Scheme && u.Host == base.Host
}

func bridgeCommand(dir, local, profile string) *exec.Cmd {
	return exec.Command(filepath.Join(dir, "bridge.exe"),
		"-home", filepath.Join(local, "LumaSync", "data"),
		"-engine", filepath.Join(dir, "syncthing.exe"),
		"-root", filepath.Join(profile, "LumaSync"),
		"-platform", "windows")
}

type result struct {
	address *url.URL
	err     error
}

type service struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	ready chan result
	done  chan struct{}
}

func launch(cmd *exec.Cmd, notify func()) (*service, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, fmt.Errorf("无法启动同步服务。%w", err)
	}
	s := &service{cmd: cmd, stdin: in, ready: make(chan result, 1), done: make(chan struct{})}
	go func() {
		r := bufio.NewReaderSize(out, 8192)
		line, _ := r.ReadSlice('\n')
		u, err := handshake(string(line))
		s.ready <- result{u, err}
		notify()
		_, _ = io.Copy(io.Discard, r)
		_ = cmd.Wait()
		close(s.done)
		notify()
	}()
	return s, nil
}

func (s *service) stop() {
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(15 * time.Second):
		_ = s.cmd.Process.Kill()
	}
}
