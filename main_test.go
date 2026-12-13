package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
)

const sample = `
mixed-port: 7890
external-controller: 0.0.0.0:9090
allow-lan: true
tun: {enable: false}
proxies:
 - {name: A, type: socks5, server: 127.0.0.1, port: 10001}
 - {name: B, type: socks5, server: 127.0.0.1, port: 10002}
proxy-groups:
 - {name: Manual, type: select, proxies: [A, B]}
rules:
 - MATCH,Manual
`

func fixture(t *testing.T) *session {
	t.Helper()
	log.SetLevel(log.SILENT)
	dir := t.TempDir()
	C.SetHomeDir(dir)
	l := library{path: filepath.Join(dir, "profiles.json"), Profiles: []profile{
		{Name: "test", Updated: time.Now(), Data: []byte(sample)},
		{Name: "second", Updated: time.Now(), Data: []byte(sample)},
	}}
	s := &session{since: time.Now(), lib: l, activate: func(*prepared) error { return nil }}
	if e := s.load(t.Context(), 0, false); e != nil {
		t.Fatal(e)
	}
	return s
}
func TestParseAndIsolation(t *testing.T) {
	s := fixture(t)
	g := s.live.cfg.General
	if !g.Tun.Enable || !g.Tun.AutoRoute || g.AllowLan || g.MixedPort != 0 || g.Mode != tunnel.Rule || !s.live.cfg.DNS.Enable {
		t.Fatal("unsafe settings")
	}
	for _, invalid := range []string{"", "<html>", "mode: rule", "proxies: [", strings.Replace(sample, "MATCH,Manual", "MATCH,Missing", 1), sample + "rule-providers:\n  x: {type: file, path: /tmp/in}\n"} {
		if _, e := parse([]byte(invalid)); e == nil {
			t.Error("accepted invalid data")
		}
	}
}
func TestProfileSwitch(t *testing.T) {
	s := fixture(t)
	for _, cmd := range []string{"use 2", "switch 2", "group 1", "nodes", "status", "profiles", "logs", "groups", "traffic"} {
		if e := s.command(t.Context(), cmd); e != nil {
			t.Fatal(e)
		}
	}
	if s.groupNow().Now() != "A" {
		t.Fatal("choice leaked between profiles")
	}
	l, e := readLibrary(s.lib.path)
	if e != nil || l.Active != 1 {
		t.Fatal("not persisted")
	}
	s.lib = l
	if e = s.command(t.Context(), "switch 1"); e != nil || s.groupNow().Now() != "B" {
		t.Fatal("choice not restored")
	}
	for _, cmd := range []string{"use 0", "switch 3", "group -1", "update", "unknown"} {
		if s.command(t.Context(), cmd) == nil {
			t.Fatal(cmd)
		}
	}
}
func TestTLSRefresh(t *testing.T) {
	s := fixture(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good":
			w.Write([]byte(strings.ReplaceAll(sample, "10001", "10003")))
		case "/redirect":
			http.Redirect(w, r, "http://127.0.0.1", 302)
		case "/bad":
			w.Write([]byte("not a profile"))
		default:
			http.Error(w, "ignored", 403)
		}
	}))
	defer server.Close()
	before := client
	defer func() { client = before }()
	client = server.Client()
	client.CheckRedirect = before.CheckRedirect
	p := &s.lib.Profiles[0]
	p.Source = server.URL + "/good"
	p.Updated = time.Now().Add(-25 * time.Hour)
	if e := s.load(t.Context(), 0, false); e != nil || !strings.Contains(string(s.current().Data), "10003") {
		t.Fatal("stale profile did not refresh")
	}
	last := s.current()
	for _, u := range []string{"/bad", "/redirect", "/denied"} {
		s.lib.Profiles[0].Source = server.URL + u + "?token=secretValue"
		if e := s.load(t.Context(), 0, true); e != nil {
			t.Fatal(e)
		}
		if s.current().Updated != last.Updated || string(s.current().Data) != string(last.Data) {
			t.Fatal("overwrote good cache")
		}
	}
	if strings.Contains(strings.Join(s.events, " "), "secretValue") {
		t.Fatal("leaked URL")
	}
}
func TestRollback(t *testing.T) {
	s := fixture(t)
	old := s.live
	calls := 0
	s.activate = func(p *prepared) error {
		calls++
		if p != old {
			return errors.New("simulated TUN failure")
		}
		return nil
	}
	if s.load(t.Context(), 1, false) == nil || s.live != old || calls != 2 || s.fatal {
		t.Fatal("rollback failed")
	}
	s.activate = func(*prepared) error { return errors.New("failed") }
	if s.load(t.Context(), 1, false) == nil || !s.fatal {
		t.Fatal("must stop after failed rollback")
	}
}
func TestLocal(t *testing.T) {
	s := fixture(t)
	f := filepath.Join(filepath.Dir(s.lib.path), "新配置.yml")
	if e := os.WriteFile(f, []byte(sample), 0600); e != nil {
		t.Fatal(e)
	}
	if e := s.lib.add(t.Context(), []string{f}); e != nil {
		t.Fatal(e)
	}
	if e := s.lib.add(t.Context(), []string{f}); e == nil {
		t.Fatal("duplicate name")
	}
	b, _ := os.ReadFile(f)
	if string(b) != sample {
		t.Fatal("original changed")
	}
	if validURL("http://localhost") || validURL("https://user:pass@example.com") || !validURL("https://example.com/x?a=b") {
		t.Fatal("URL validation")
	}
	if clean("\x1b[2J\nhello") != "[2Jhello" {
		t.Fatal("terminal escape")
	}
}
func TestApplyWithoutDevice(t *testing.T) {
	s := fixture(t)
	defer executor.Shutdown()
	executor.ApplyConfig(s.live.cfg, true)
	if tunnel.Proxies()["Manual"] == nil {
		t.Fatal("core did not apply proxies")
	}
}
func BenchmarkParse(b *testing.B) {
	log.SetLevel(log.SILENT)
	C.SetHomeDir(b.TempDir())
	for b.Loop() {
		if _, e := parse([]byte(sample)); e != nil {
			b.Fatal(e)
		}
	}
}

func BenchmarkCoreParse(b *testing.B) {
	log.SetLevel(log.SILENT)
	C.SetHomeDir(b.TempDir())
	for b.Loop() {
		if _, e := config.Parse([]byte(sample)); e != nil {
			b.Fatal(e)
		}
	}
}
func TestLostNode(t *testing.T) {
	s := fixture(t)
	if e := s.selectNode("2"); e != nil {
		t.Fatal(e)
	}
	p := s.current()
	p.Data = []byte(strings.ReplaceAll(strings.ReplaceAll(sample, "name: B", "name: C"), "A, B", "A, C"))
	if e := s.commit(0, p); e != nil {
		t.Fatal(e)
	}
	if s.groupNow().Now() != "A" || !strings.Contains(strings.Join(s.events, " "), "不可用") {
		t.Fatal("fallback failed")
	}
}
func TestPersistenceRollback(t *testing.T) {
	s := fixture(t)
	s.lib.path = filepath.Join(t.TempDir(), "missing", "test.json")
	if s.selectNode("2") == nil || s.groupNow().Now() != "A" {
		t.Fatal("selection changed after failed write")
	}
	before := s.live
	if s.load(t.Context(), 1, false) == nil || s.live != before || s.lib.Active != 0 {
		t.Fatal("profile changed after failed write")
	}
}
func TestSingleInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	open := func() *os.File {
		f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			t.Fatal(e)
		}
		return f
	}
	f, g := open(), open()
	defer g.Close()
	if lock(f) != nil || lock(g) == nil {
		t.Fatal("lock conflict not detected")
	}
	f.Close()
	if lock(g) != nil {
		t.Fatal("lock was not released")
	}
}

func TestNodesOnly(t *testing.T) {
	fixture(t)
	p, e := parse([]byte(strings.Split(sample, "proxy-groups:")[0]))
	if e != nil {
		t.Fatal(e)
	}
	if len(p.groups) != 1 || p.groups[0].Now() != "A" || len(p.cfg.Rules) != 1 {
		t.Fatal("missing default group or route")
	}
}
