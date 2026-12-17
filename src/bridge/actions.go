package main

import (
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

type Action struct {
	Action, ID, Name, Path, From string
	Peers                        []string
	Paused, Confirm              bool
}
type Device struct {
	ID   string `json:"deviceID"`
	Name string `json:"name"`
}
type Folder struct {
	ID       string         `json:"id"`
	Label    string         `json:"label"`
	Path     string         `json:"path"`
	Paused   bool           `json:"paused"`
	Devices  []Device       `json:"devices"`
	Stats    Obj            `json:"stats"`
	Progress map[string]Obj `json:"progress"`
}
type Invitation struct {
	OfferedBy map[string]struct {
		Label            string `json:"label"`
		ReceiveEncrypted bool   `json:"receiveEncrypted"`
		RemoteEncrypted  bool   `json:"remoteEncrypted"`
	} `json:"offeredBy"`
}
type Config struct {
	Folders []Folder
	Devices []Device
}

func (s *Server) state(cfg Config) (any, error) {
	var connections struct {
		Connections map[string]Obj
		Total       Obj
	}
	if e := s.get("system/connections", &connections); e != nil {
		return nil, e
	}
	var offers map[string]Invitation
	var pending map[string]Device
	discovery := s.discoverCache()
	if e := s.get("cluster/pending/folders", &offers); e != nil {
		return nil, e
	}
	if e := s.get("cluster/pending/devices", &pending); e != nil {
		return nil, e
	}

	nearby := []string{}
	for id, c := range discovery {
		if id != s.id && len(c.Addresses) > 0 && !slices.ContainsFunc(cfg.Devices, func(d Device) bool { return d.ID == id }) {
			nearby = append(nearby, id)
		}
	}
	slices.Sort(nearby)
	for i := range cfg.Folders {
		f := &cfg.Folders[i]
		f.Progress = map[string]Obj{}
		if f.Paused {
			continue
		}
		query := "?folder=" + url.QueryEscape(f.ID)
		if e := s.get("db/status"+query, &f.Stats); e != nil {
			f.Stats = Obj{"state": "unknown"}
			continue
		}
		for _, d := range f.Devices {
			if d.ID == s.id || connections.Connections[d.ID]["connected"] != true {
				continue
			}
			var c Obj
			if s.get("db/completion"+query+"&device="+url.QueryEscape(d.ID), &c) == nil {
				f.Progress[d.ID] = c
			}
		}
	}
	if cfg.Folders == nil {
		cfg.Folders = []Folder{}
	}
	awaiting := []string{}
	var stats map[string]struct{ LastSeen string }
	if s.get("stats/device", &stats) == nil {
		for _, d := range cfg.Devices {
			t := stats[d.ID].LastSeen
			if d.ID != s.id && connections.Connections[d.ID]["connected"] != true && (t == "" || strings.HasPrefix(t, "1970-") || strings.HasPrefix(t, "0001-")) {
				awaiting = append(awaiting, d.ID)
			}
		}
	}
	pair := s.snapshot()
	return Obj{"id": s.id, "platform": s.platform, "recovery": s.recoveryState(), "pairVersion": pair.Version, "pairRoutes": pair.Routes, "pairCode": pair.Code, "awaiting": awaiting, "devices": cfg.Devices, "folders": cfg.Folders, "connections": connections.Connections, "stats": connections.Total, "pending": pending, "offers": offers, "nearby": nearby}, nil
}
func containsPath(parent, p string) bool {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		parent = strings.ToLower(parent)
		p = strings.ToLower(p)
	}
	rel, e := filepath.Rel(parent, p)
	return e == nil && (rel == "." || filepath.IsLocal(rel))
}
func overlap(a, b string) bool { return containsPath(a, b) || containsPath(b, a) }
func realPath(p string) string {
	if resolved, e := filepath.EvalSymlinks(p); e == nil {
		return resolved
	}
	return filepath.Clean(p)
}
func (s *Server) validate(p string, existing []Folder) (string, bool, error) {
	if !filepath.IsAbs(p) {
		return "", false, errors.New("请先选择一个现有文件夹")
	}
	path := realPath(p)
	if runtime.GOOS == "windows" && strings.HasPrefix(path, `\\`) {
		return "", false, errors.New("请使用本机磁盘上的文件夹")
	}
	if filepath.Dir(path) == path || overlap(realPath(s.home), path) || containsPath(path, realPath(filepath.Dir(s.root))) {
		return "", false, errors.New("请选一个单独的文件夹，不能同步整个磁盘、主目录或轻同步配置")
	}
	if s.platform == "android" {
		storage := realPath(filepath.Dir(filepath.Dir(s.root)))
		if !containsPath(storage, path) || containsPath(filepath.Join(storage, "Android"), path) {
			return "", false, errors.New("请选择手机内部存储中的普通文件夹")
		}
	}
	for _, f := range existing {
		if overlap(realPath(f.Path), path) {
			return "", false, errors.New("该目录或其上下级目录已添加，请选择另一个位置")
		}
	}
	for dir := path; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, e := os.Lstat(filepath.Join(dir, ".stfolder")); e == nil {
			return "", false, errors.New("此目录或上级目录已有 Syncthing 标记。为避免两个任务同时写入，请选择其他目录")
		}
	}
	if _, e := os.Lstat(filepath.Join(path, "config.xml")); e == nil {
		if _, e := os.Lstat(filepath.Join(path, "key.pem")); e == nil {
			return "", false, errors.New("此目录含设备私钥，请选择其他文件夹")
		}
	}
	fd, e := os.Open(path)
	if e != nil {
		return "", false, errors.New("该目录不可访问，请检查路径及文件权限")
	}
	defer fd.Close()
	info, e := fd.Stat()
	if e != nil || !info.IsDir() {
		return "", false, errors.New("请选择有效文件夹")
	}
	files, err := fd.Readdirnames(1)
	if err != nil && err != io.EOF {
		return "", false, errors.New("无法读取文件夹，请确认已授予访问权限")
	}
	return path, len(files) > 0, nil
}
func members(self string, peers []string, devices []Device) ([]Obj, error) {
	out := []Obj{{"deviceID": self}}
	seen := map[string]bool{self: true}
	for _, id := range peers {
		if seen[id] || !slices.ContainsFunc(devices, func(d Device) bool { return d.ID == id }) {
			return nil, errors.New("设备列表已变化，请重新选择")
		}
		seen[id] = true
		out = append(out, Obj{"deviceID": id})
	}
	return out, nil
}
func (s *Server) action(a Action) (any, error) {
	if a.Action == "pick" {
		return pick()
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	if a.Action == "activity" {
		var events []Obj
		e := s.get("events/disk?since=0&limit=60&timeout=0", &events)
		return Obj{"events": events}, e
	}
	var cfg Config
	if e := s.get("config", &cfg); e != nil {
		return nil, e
	}
	name := strings.TrimSpace(a.Name)
	if utf8.RuneCountInString(name) > 120 {
		return nil, errors.New("名称过长，请限制在 120 个字以内")
	}
	exists := func(id string) bool {
		return slices.ContainsFunc(cfg.Devices, func(d Device) bool { return d.ID == id })
	}
	switch a.Action {
	case "state":
		return s.state(cfg)
	case "addDevice", "acceptDevice", "retry":
		return s.pairDevice(a, name, cfg)
	case "rename", "removeDevice":
		if !exists(a.ID) {
			return nil, errors.New("设备不存在")
		}
		p := "/rest/config/devices/" + url.PathEscape(a.ID)
		if a.Action == "rename" && name != "" {
			return nil, s.call("PATCH", p, Obj{"name": name}, nil)
		}
		if a.Action == "removeDevice" && a.ID != s.id {
			return nil, s.call("DELETE", p, nil, nil)
		}
		return nil, errors.New("请检查设备名称或所选设备")
	case "dismissDevice":
		return nil, s.call("DELETE", "/rest/cluster/pending/devices?device="+url.QueryEscape(a.ID), nil, nil)
	case "dismissOffer":
		return nil, s.call("DELETE", "/rest/cluster/pending/folders?folder="+url.QueryEscape(a.ID)+"&device="+url.QueryEscape(a.From), nil, nil)
	case "addFolder", "accept":
		if name == "" {
			return nil, errors.New("请填写文件夹名称")
		}
		id := "luma-" + random(10)
		if a.Action == "accept" {
			var offers map[string]Invitation
			if e := s.get("cluster/pending/folders", &offers); e != nil {
				return nil, e
			}
			invite, ok := offers[a.ID].OfferedBy[a.From]
			if !ok || !exists(a.From) {
				return nil, errors.New("共享邀请已失效，请刷新")
			}
			if invite.RemoteEncrypted || invite.ReceiveEncrypted {
				return nil, errors.New("暂不支持仅存储密文的目录")
			}
			if slices.ContainsFunc(cfg.Folders, func(f Folder) bool { return f.ID == a.ID }) {
				return nil, errors.New("该目录已在本机，请通过管理共享添加设备")
			}
			id = a.ID
			a.Peers = []string{a.From}
		}
		devices, e := members(s.id, a.Peers, cfg.Devices)
		if e != nil {
			return nil, e
		}
		path, nonempty, e := s.validate(a.Path, cfg.Folders)
		if e != nil {
			return nil, e
		}
		if a.Action == "accept" && nonempty && !a.Confirm {
			return Obj{"needsConfirm": true}, nil
		}
		body := Obj{"id": id, "label": name, "path": path, "type": "sendreceive", "devices": devices, "ignorePerms": true, "rescanIntervalS": 300, "fsWatcherEnabled": true, "fsWatcherDelayS": 2, "versioning": Obj{"type": "simple", "params": Obj{"keep": "5", "cleanoutDays": "30"}}}
		return Obj{"id": id}, s.call("POST", "/rest/config/folders", body, nil)
	}
	idx := slices.IndexFunc(cfg.Folders, func(f Folder) bool { return f.ID == a.ID })
	if idx < 0 {
		return nil, errors.New("文件夹已移除，请刷新")
	}
	f := cfg.Folders[idx]
	p := "/rest/config/folders/" + url.PathEscape(f.ID)
	switch a.Action {
	case "share":
		list, e := members(s.id, a.Peers, cfg.Devices)
		if e != nil {
			return nil, e
		}
		return nil, s.call("PATCH", p, Obj{"devices": list}, nil)
	case "pause":
		return nil, s.call("PATCH", p, Obj{"paused": a.Paused}, nil)
	case "removeFolder":
		return nil, s.call("DELETE", p, nil, nil)
	case "open":
		return nil, openDir(f.Path)
	case "scan":
		go s.call("POST", "/rest/db/scan?folder="+url.QueryEscape(f.ID), nil, nil)
		return nil, nil
	}
	return nil, errors.New("不支持该操作")
}
