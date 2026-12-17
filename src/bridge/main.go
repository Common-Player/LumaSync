package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/*
var files embed.FS

type peerIdentity string
type Obj = map[string]any
type Server struct {
	local                        localInfo
	home, root, platform, engine string
	id, key, base                string
	client                       http.Client
	lock                         sync.Mutex
}

func random(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func loopback() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }
func (s *Server) cmd(args ...string) *exec.Cmd {
	cmd := exec.Command(s.engine, args...)
	prepare(cmd)
	// Do not inherit overrides from a separate Syncthing installation.
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "ST") && !strings.HasPrefix(v, "GODEBUG=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "STMONITORED=yes", "STNOUPGRADE=1", "STVERSIONEXTRA=LumaSync")
	if s.platform == "android" {
		cmd.Env = append(cmd.Env, "HOME="+s.home, "TMPDIR="+s.home)
	}
	cmd.Dir = s.home
	return cmd
}
func (s *Server) setup() error {
	if err := os.MkdirAll(s.home, 0700); err != nil {
		return err
	}
	path := filepath.Join(s.home, "config.xml")
	if _, e := os.Stat(path); os.IsNotExist(e) {
		cmd := s.cmd("generate", "--home="+s.home, "--gui-user=luma", "--gui-password=-")
		cmd.Stdin = strings.NewReader(random(24) + "\n")
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("未能创建独立设备身份 (%v)", err)
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		if s.platform == "android" {
			// The platform hostname is usually "localhost".
			b = bytes.Replace(b, []byte(`name="localhost"`), []byte(`name="安卓手机"`), 1)
		}
		for k, v := range map[string]string{"crashReportingEnabled": "false", "startBrowser": "false", "autoUpgradeIntervalH": "0", "urAccepted": "-1"} {
			start, end := "<"+k+">", "</"+k+">"
			a, tail, ok := strings.Cut(string(b), start)
			_, c, ok2 := strings.Cut(tail, end)
			if ok && ok2 {
				b = []byte(a + start + v + end + c)
			}
		}
		if e := os.WriteFile(path+".tmp", b, 0600); e != nil {
			return e
		}
		if e := os.Rename(path+".tmp", path); e != nil {
			return e
		}
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	var settings struct {
		Key      string `xml:"gui>apikey"`
		Password string `xml:"gui>password"`
	}
	if xml.Unmarshal(b, &settings) != nil || settings.Key == "" || settings.Password == "" {
		return errors.New("配置不完整，请检查轻同步的数据目录")
	}
	s.key = settings.Key
	return migrateDiscovery(s.home, b)
}
func (s *Server) call(method, path string, body, out any) error {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req, e := http.NewRequest(method, s.base+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("X-API-Key", s.key)
	req.Header.Set("Content-Type", "application/json")
	res, e := s.client.Do(req)
	if e != nil {
		return errors.New("同步服务未就绪，请稍后重试")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 400))
		return fmt.Errorf("同步服务返回 %d · %s", res.StatusCode, strings.TrimSpace(string(msg)))
	}
	if id, ok := out.(*peerIdentity); ok {
		*id = peerIdentity(res.Header.Get("X-Syncthing-ID"))
		return nil
	}
	if buf, ok := out.(*bytes.Buffer); ok {
		_, e = io.Copy(buf, res.Body)
		return e
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	_, e = io.Copy(io.Discard, res.Body)
	return e
}
func (s *Server) get(p string, v any) error { return s.call("GET", "/rest/"+p, nil, v) }
func (s *Server) run() error {
	if !filepath.IsAbs(s.home) || !filepath.IsAbs(s.engine) || !filepath.IsAbs(s.root) {
		return errors.New("请从轻同步应用启动")
	}
	if err := s.setup(); err != nil {
		return err
	}
	local, e := loopback()
	if e != nil {
		return e
	}
	defer local.Close()
	api, e := loopback()
	if e != nil {
		return e
	}
	address := api.Addr().String()
	s.base = "http://" + address
	s.client = http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 8}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	cmd := s.cmd("serve", "--home="+s.home, "--gui-address="+address, "--no-browser", "--no-restart", "--no-upgrade", "--log-file=-", "--log-level=WARN")
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	api.Close()
	if e = cmd.Start(); e != nil {
		return e
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer func() {
		select {
		case <-done:
			return
		default:
		}
		go s.call("POST", "/rest/system/shutdown", nil, nil)
		select {
		case <-done:
		case <-time.After(9 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() { s.consumeInput(os.Stdin); cancel() }()
	for i := 0; i < 200; i++ {
		var identity peerIdentity
		if s.get("system/ping", &identity) == nil && len(identity) == 63 {
			s.id = string(identity)
			break
		}
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return errors.New("同步引擎启动失败，请检查是否已运行另一个轻同步实例")
		case <-time.After(100 * time.Millisecond):
		}
	}
	if s.id == "" {
		return errors.New("启动超时，请重新打开轻同步")
	}
	var options struct{ ListenAddresses []string }
	if err := s.get("config/options", &options); err != nil {
		return err
	}
	s.local.listen = options.ListenAddresses
	go s.pollDiscovery(ctx)
	go s.pollExternal(ctx)
	go s.relayCallbacks(ctx)
	go s.watchRoutes(ctx)
	prefix := "/" + random(32) + "/"
	origin := "http://" + local.Addr().String()
	srv := http.Server{Handler: s.handler(prefix, origin), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 45 * time.Second}
	defer srv.Close()
	fail := make(chan error, 1)
	go func() { fail <- srv.Serve(local) }()
	fmt.Println(origin + prefix)
	if s.platform == "android" {
		go s.notifyInvites(ctx)
	}
	select {
	case <-ctx.Done():
		return nil
	case <-done:
		return errors.New("同步引擎意外停止")
	case e := <-fail:
		return e
	}
}
func (s *Server) handler(prefix, origin string) http.Handler {
	sub, _ := fs.Sub(files, "web")
	assets := http.StripPrefix(prefix, http.FileServer(http.FS(sub)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if "http://"+r.Host != origin || !strings.HasPrefix(r.URL.Path, prefix) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin) {
			http.NotFound(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, prefix)
		if r.Method == "GET" {
			if path == "code.png" {
				code := s.snapshotCode(r.URL.Query().Get("v"))
				if code == "" {
					http.Error(w, "Reload pairing ID", 410)
					return
				}
				var img bytes.Buffer
				if s.call("GET", "/qr/?text="+url.QueryEscape(code), nil, &img) != nil {
					http.Error(w, "QR unavailable", 503)
					return
				}
				h.Set("Content-Type", "image/png")
				w.Write(img.Bytes())
				return
			}
			// Keep WebView script loading independent of Windows registry MIME overrides.
			switch filepath.Ext(path) {
			case ".js":
				h.Set("Content-Type", "text/javascript; charset=utf-8")
			case ".css":
				h.Set("Content-Type", "text/css; charset=utf-8")
			case ".svg":
				h.Set("Content-Type", "image/svg+xml")
			}
			assets.ServeHTTP(w, r)
			return
		}
		if path != "api" || r.Method != "POST" || r.Header.Get("X-Luma") != "1" {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "application/json; charset=utf-8")
		var a Action
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&a) != nil {
			http.Error(w, "{}", 400)
			return
		}
		result, err := s.action(a)
		if err != nil {
			w.WriteHeader(400)
			result = Obj{"error": err.Error()}
		}
		if result == nil {
			result = Obj{"ok": true}
		}
		json.NewEncoder(w).Encode(result)
	})
}
func main() {
	var s Server
	flag.StringVar(&s.home, "home", "", "Private data directory")
	flag.StringVar(&s.root, "root", "", "Location hint, never created automatically")
	flag.StringVar(&s.engine, "engine", "", "Syncthing executable")
	flag.StringVar(&s.platform, "platform", "", "Host platform")
	flag.Parse()
	if err := s.run(); err != nil {
		fmt.Println("ERROR " + err.Error())
		os.Exit(1)
	}
}
