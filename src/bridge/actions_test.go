package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderBoundaries(t *testing.T) {
	base := t.TempDir()
	mk := func(p string) string {
		path := filepath.Join(base, p)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	s := Server{home: mk("private/service"), root: filepath.Join(base, "LumaSync")}
	parent := mk("parent")
	child := mk("parent/child")
	other := mk("parent-2")
	if _, used, e := s.validate(other, []Folder{{Path: parent}}); e != nil || used {
		t.Errorf("independent empty path: %v", e)
	}
	addFile := func(dir, name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	addFile(other, "one")
	if _, used, e := s.validate(other, nil); e != nil || !used {
		t.Error("nonempty paths should require merge confirmation")
	}
	for _, p := range []string{parent, child, base, s.home, filepath.Dir(s.home), mk("private/service/keys"), "", "relative"} {
		if _, _, e := s.validate(p, []Folder{{Path: child}}); e == nil {
			t.Error("expected refusal", p)
		}
	}
	if _, _, e := s.validate(child, []Folder{{Path: parent}}); e == nil {
		t.Error("nested roots not detected")
	}
	if _, _, e := s.validate(other, []Folder{{Path: parent}}); e != nil {
		t.Error(e)
	}
	mk("parent/.stfolder")
	if _, _, e := s.validate(child, nil); e == nil {
		t.Error("existing external task not detected")
	}
	addFile(other, "config.xml")
	addFile(other, "key.pem")
	if _, _, e := s.validate(other, nil); e == nil {
		t.Error("refuse to share config")
	}
}
func TestConsent(t *testing.T) {
	devices := []Device{{ID: "other"}, {ID: "self"}}
	if m, e := members("self", nil, devices); e != nil || len(m) != 1 || m[0]["deviceID"] != "self" {
		t.Error("no implicit shares")
	}
	for _, list := range [][]string{{"new"}, {"self"}, {"other", "other"}} {
		if _, e := members("self", list, devices); e == nil {
			t.Error(list)
		}
	}
}
func TestOrigin(t *testing.T) {
	s := Server{}
	base := "http://127.0.0.1:44042"
	h := s.handler("/secret/", base)
	for _, x := range []struct {
		host, path, origin, header string
		code                       int
	}{
		{base, "/secret/", "", "", 200}, {base, "/secret/app.js", "", "", 200},
		{base, "/secret/api", "http://example.com", "1", 404}, {"http://example.com", "/secret/", "", "", 404},
		{base, "/guess/", "", "", 404}, {base, "/secret/api", base, "", 404}} {
		m := "GET"
		if strings.HasSuffix(x.path, "api") {
			m = "POST"
		}
		r := httptest.NewRequest(m, x.host+x.path, nil)
		r.Header.Set("Origin", x.origin)
		r.Header.Set("X-Luma", x.header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != x.code {
			t.Errorf("%+v: %v", x, w.Code)
		}
	}
}
