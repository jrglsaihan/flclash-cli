package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/tunnel/statistic"
	"net"
	"net/http"
	"time"
)

//go:embed web/*
var assets embed.FS

type dashboard struct {
	server *http.Server
	url    string
}
type action struct {
	Op              string
	Index, Revision int
	Name            string
}
type webCall struct {
	action
	reply chan []byte
}
type item struct {
	Name, Protocol string
	result
}
type screen struct {
	Version, Mode, Current, Error string
	Profiles, Groups, Logs        []string
	Nodes                         []item
	Profile, Group, Revision      int
	Seconds, Up, Down             int64
	Testing, Selectable           bool
}

func (s *session) snapshot() screen {
	up, down := statistic.DefaultManager.Now()
	v := screen{Version: version, Mode: s.mode, Profile: s.lib.Active + 1, Group: s.group + 1, Logs: s.events, Testing: s.testing,
		Revision: s.revision, Seconds: int64(time.Since(s.since).Seconds()), Up: up, Down: down}
	for _, p := range s.lib.Profiles {
		v.Profiles = append(v.Profiles, clean(p.Name))
	}
	for _, g := range s.live.groups {
		v.Groups = append(v.Groups, clean(g.Name()))
	}
	if g := s.groupNow(); g != nil {
		_, v.Selectable = g.(outboundgroup.SelectAble)
		v.Current = clean(g.Now())
		for _, p := range g.Proxies() {
			v.Nodes = append(v.Nodes, item{clean(p.Name()), p.Type().String(), s.delay[p.Name()]})
		}
	}
	return v
}

// All access to the session is serialized with commands from stdin.
func (s *session) serve(ctx context.Context, c webCall) {
	var e error
	a := c.action
	switch {
	case a.Op == "state":
	case a.Revision != s.revision:
		e = errors.New("配置已变化，请重新选择")
	case a.Op == "test" && a.Index == 0:
		e = s.command(ctx, "test")
	case a.Op == "use" || a.Op == "test":
		g := s.groupNow()
		if g == nil {
			e = errors.New("没有可用策略组")
			break
		}
		ps := g.Proxies()
		if a.Index < 1 || a.Index > len(ps) || clean(ps[a.Index-1].Name()) != a.Name {
			e = errors.New("节点列表已变化，请重新选择")
			break
		}
		e = s.command(ctx, fmt.Sprintf("%s %d", a.Op, a.Index))
	case a.Op == "group" || a.Op == "switch":
		e = s.command(ctx, fmt.Sprintf("%s %d", a.Op, a.Index))
	default:
		e = errors.New("不支持的操作")
	}
	v := s.snapshot()
	if e != nil {
		v.Error = e.Error()
	}
	b, _ := json.Marshal(v)
	c.reply <- b
}

func newDashboard(ctx context.Context, calls chan<- webCall) (*dashboard, error) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	origin := "http://" + l.Addr().String()
	key := make([]byte, 32)
	rand.Read(key)
	token := hex.EncodeToString(key)
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 65 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Host != l.Addr().String() {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path != "/api" {
			path := r.URL.Path
			if path == "/" {
				path = "/index.html"
			}
			kind, ok := map[string]string{"/index.html": "text/html; charset=utf-8", "/app.js": "text/javascript; charset=utf-8", "/app.css": "text/css; charset=utf-8", "/icon.svg": "image/svg+xml"}[path]
			if !ok || r.Method != "GET" {
				http.NotFound(w, r)
				return
			}
			data, e := assets.ReadFile("web" + path)
			if e != nil {
				w.WriteHeader(500)
				return
			}
			w.Header().Set("Content-Type", kind)
			w.Write(data)
			return
		}
		if r.Method != "POST" || r.Header.Get("Origin") != origin || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.WriteHeader(403)
			return
		}
		var a action
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&a) != nil {
			w.WriteHeader(400)
			return
		}
		c := webCall{a, make(chan []byte, 1)}
		select {
		case calls <- c:
		case <-ctx.Done():
			return
		case <-r.Context().Done():
			return
		case <-time.After(4 * time.Second):
			w.WriteHeader(503)
			return
		}
		select {
		case b := <-c.reply:
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		case <-ctx.Done():
			return
		case <-r.Context().Done():
			return
		}
	})
	go server.Serve(l)
	return &dashboard{server, origin + "/#" + token}, nil
}
func (s *session) openUI(ctx context.Context) error {
	if s.ui == nil {
		calls := make(chan webCall)
		d, e := newDashboard(ctx, calls)
		if e != nil {
			return errors.New("无法启动本机页面")
		}
		s.ui = d
		s.web = calls
	}
	fmt.Println("网页仅限本机访问。若浏览器没有打开，请复制下列临时链接，请勿分享：")
	fmt.Println(s.ui.url)
	if launchBrowser(s.ui.url) != nil {
		fmt.Println("请手动在本机浏览器粘贴上方链接。")
	}
	return nil
}
func (s *session) closeUI() {
	if s.ui != nil {
		s.ui.server.Close()
		s.ui = nil
		s.web = nil
	}
}
