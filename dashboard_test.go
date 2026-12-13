package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
)

func TestDashboard(t *testing.T) {
	s := fixture(t)
	s.mode = "TUN"
	s.lib.Profiles[0].Source = "https://example.com/private-token"
	s.web = make(chan webCall)
	d, err := newDashboard(t.Context(), s.web)
	if err != nil {
		t.Fatal(err)
	}
	defer d.server.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case c := <-s.web:
				s.serve(t.Context(), c)
			}
		}
	}()
	root, key, _ := strings.Cut(d.url, "/#")
	request := func(origin, token, data string, status int) screen {
		t.Helper()
		req, _ := http.NewRequest("POST", root+"/api", strings.NewReader(data))
		req.Header.Set("Origin", origin)
		req.Header.Set("Authorization", "Bearer "+token)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != status || strings.Contains(string(b), "private-token") || strings.Contains(string(b), "127.0.0.1") {
			t.Fatal("bad response or leaked profile")
		}
		var state screen
		if status == 200 && json.Unmarshal(b, &state) != nil {
			t.Fatal("bad JSON")
		}
		return state
	}
	request(root, "wrong", "{}", 403)
	request("https://example.com", key, "{}", 403)
	view := request(root, key, `{"Op":"state"}`, 200)
	if view.Current != "A" || len(view.Nodes) != 2 {
		t.Fatal(view)
	}
	view = request(root, key, `{"Op":"use","Index":2,"Name":"B","Revision":1}`, 200)
	if view.Current != "B" || view.Error != "" {
		t.Fatal(view)
	}
	view = request(root, key, `{"Op":"use","Index":1,"Name":"A","Revision":1}`, 200)
	if view.Current != "B" || view.Error == "" {
		t.Fatal("stale mutation")
	}
	view = request(root, key, `{"Op":"exit","Revision":2}`, 200)
	if view.Error == "" {
		t.Fatal("arbitrary command accepted")
	}
}
func TestNetworkDefaults(t *testing.T) {
	s := fixture(t)
	if s.live.cfg.General.Tun.Stack != C.TunMips || !s.live.cfg.General.TCPConcurrent || s.live.cfg.General.IPv6 {
		t.Fatal("incorrect defaults")
	}
	p, e := parse([]byte(strings.Replace(sample, "enable: false", "enable: false, stack: mixed, mtu: 1400", 1) + "tcp-concurrent: false\n"))
	if e != nil || p.cfg.General.Tun.MTU != 1400 || p.cfg.General.Tun.Stack != C.TunMixed || p.cfg.General.TCPConcurrent {
		t.Fatal(e)
	}
}
func TestRefusal(t *testing.T) {
	s := fixture(t)
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	p := s.current()
	p.Data = []byte(strings.ReplaceAll(sample, "10001", port))
	if e = s.commit(0, p); e != nil {
		t.Fatal(e)
	}
	if e = s.command(t.Context(), "test 1"); e != nil {
		t.Fatal(e)
	}
	if s.delay["A"].Reason != "连接被拒绝" || len(s.delay) != 1 {
		t.Fatalf("wrong classification %v", s.delay)
	}
}
func TestLocalForwarding(t *testing.T) {
	s := fixture(t)
	p, e := parse([]byte(strings.Replace(sample, "MATCH,Manual", "MATCH,DIRECT", 1)))
	if e != nil {
		t.Fatal(e)
	}
	p.cfg.General.Tun.Enable = false
	executor.ApplyConfig(p.cfg, true)
	defer executor.Shutdown()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer target.Close()
	l, e := localListener()
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	u, _ := url.Parse("http://" + l.Address())
	c := http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
	resp, e := c.Get(target.URL)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatal(resp.StatusCode)
	}
	previous := C.DefaultTestURL
	C.DefaultTestURL = target.URL
	defer func() { C.DefaultTestURL = previous }()
	if e = s.beginTest(t.Context(), []C.Proxy{p.cfg.Proxies["DIRECT"]}, false); e != nil || s.delay["DIRECT"].MS == 0 {
		t.Fatal(e, s.delay)
	}
}
