package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/common/yaml"
	"github.com/metacubex/mihomo/config"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
)

type prepared struct {
	cfg    *config.Config
	groups []outboundgroup.ProxyGroup
}

var badConfig = errors.New("配置校验失败，请检查 YAML、节点协议、规则及资源文件")

func parse(data []byte) (out *prepared, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = badConfig
		}
	}()
	raw, e := config.UnmarshalRawConfig(data)
	if e != nil || len(raw.Proxy)+len(raw.ProxyProvider) == 0 {
		return nil, badConfig
	}
	// Keep ownership of the OS-facing settings. Only the routing data comes from the profile.
	safe := config.DefaultRawConfig()
	safe.Proxy, safe.ProxyGroup, safe.ProxyProvider = raw.Proxy, raw.ProxyGroup, raw.ProxyProvider
	safe.Rule, safe.RuleProvider, safe.SubRules = raw.Rule, raw.RuleProvider, raw.SubRules
	safe.Hosts, safe.Sniffer, safe.DNS = raw.Hosts, raw.Sniffer, raw.DNS
	safe.DNS.Enable = true
	safe.DNS.Listen = ""
	safe.GeodataMode, safe.UnifiedDelay = raw.GeodataMode, raw.UnifiedDelay
	safe.Tun.Enable = true
	// Keep FlClash defaults when these options are omitted, but respect explicit YAML.
	var options struct {
		IPv6       bool `yaml:"ipv6"`
		Concurrent bool `yaml:"tcp-concurrent"`
	}
	options.Concurrent = true
	if yaml.Unmarshal(data, &options) != nil {
		return nil, badConfig
	}
	safe.IPv6 = options.IPv6
	safe.TCPConcurrent = options.Concurrent
	safe.Tun.Stack = raw.Tun.Stack
	if raw.Tun.MTU >= 1280 && raw.Tun.MTU <= 9000 {
		safe.Tun.MTU = raw.Tun.MTU
	}
	safe.Interface = raw.Interface
	safe.LogLevel = log.SILENT
	safe.Profile.StoreSelected = false
	safe.Mode = tunnel.Rule
	for _, providers := range []map[string]map[string]any{safe.ProxyProvider, safe.RuleProvider} {
		for _, v := range providers {
			if v["type"] == "inline" {
				continue
			}
			u, _ := v["url"].(string)
			if v["type"] != "http" || !validURL(u) {
				return nil, errors.New("外部资源仅支持 HTTPS 或 inline")
			}
			delete(v, "path") // use core's URL-derived cache path, never an arbitrary filename
		}
	}
	var order []string
	for _, g := range raw.ProxyGroup {
		if name, ok := g["name"].(string); ok {
			order = append(order, name)
		}
	}
	if len(safe.Rule) == 0 {
		if len(order) > 0 {
			safe.Rule = []string{"MATCH," + order[0]}
		} else if len(safe.Proxy) > 0 {
			defaultName, ok := safe.Proxy[0]["name"].(string)
			if !ok {
				return nil, badConfig
			}
			safe.ProxyGroup = []map[string]any{{"name": "CLI Select", "type": "select", "include-all": true, "default-selected": defaultName}}
			order = []string{"CLI Select"}
			safe.Rule = []string{"MATCH,CLI Select"}
		} else {
			return nil, badConfig
		}
	}
	cfg, e := config.ParseRawConfig(safe)
	if e != nil {
		return nil, badConfig
	}
	out = &prepared{cfg: cfg}
	if len(order) == 0 {
		// This group is informational when rules point directly to named proxies.
		order = []string{"GLOBAL"}
	}
	for _, n := range order {
		if p := cfg.Proxies[n]; p != nil {
			if g, ok := p.Adapter().(outboundgroup.ProxyGroup); ok {
				out.groups = append(out.groups, g)
			}
		}
	}
	return out, nil
}

// This fork loads providers asynchronously. Stage HTTP providers before replacing
// live rules, and avoid starting their refresh loops a second time.
type readyProxies struct{ P.ProxyProvider }

func (readyProxies) Initial() error { return nil }

type readyRules struct{ P.RuleProvider }

func (readyRules) Initial() error { return nil }
func (p *prepared) stage() error {
	failure := errors.New("外部节点或规则资源加载失败")
	for n, v := range p.cfg.Providers {
		if v.VehicleType() == P.HTTP {
			if v.Initial() != nil || v.Count() == 0 {
				return failure
			}
			p.cfg.Providers[n] = readyProxies{v}
		}
	}
	for n, v := range p.cfg.RuleProviders {
		if v.VehicleType() == P.HTTP {
			if v.Initial() != nil || v.Count() == 0 {
				return failure
			}
			p.cfg.RuleProviders[n] = readyRules{v}
		}
	}
	return nil
}
func (p *prepared) restore(choices map[string]string) bool {
	missing := false
	for _, g := range p.groups {
		if choice, exists := choices[g.Name()]; exists {
			s, ok := g.(outboundgroup.SelectAble)
			if !ok || s.Set(choice) != nil {
				missing = true
			}
		}
	}
	return missing
}
func apply(p *prepared) error {
	executor.ApplyConfig(p.cfg, true)
	// FlClash disables updateTun in ApplyConfig. ReCreateTun marks Enable
	// false on failure and reuses the device on unchanged configurations.
	listener.ReCreateTun(p.cfg.General.Tun, tunnel.Tunnel)
	if !listener.GetTunConf().Enable {
		return errors.New("TUN 创建失败，请检查管理员权限、驱动及其他 VPN 是否冲突")
	}
	return nil
}

type session struct {
	lib      library
	live     *prepared
	group    int
	since    time.Time
	events   []string
	delay    map[string]result
	fatal    bool
	mode     string
	ui       *dashboard
	web      chan webCall
	tests    chan measurement
	testing  bool
	revision int
	activate func(*prepared) error
}

func (s *session) note(t string) {
	fmt.Println(t)
	if len(s.events) >= 40 {
		s.events = s.events[1:]
	}
	s.events = append(s.events, time.Now().Format("15:04:05")+"  "+t)
}
func (s *session) current() profile { return s.lib.Profiles[s.lib.Active] }
func (s *session) commit(i int, p profile) error {
	next, e := parse(p.Data)
	if e != nil {
		return e
	}
	if e = next.stage(); e != nil {
		return e
	}
	missing := next.restore(p.Choices)
	old := s.live
	l := s.lib
	l.Active = i
	l.Profiles = append([]profile(nil), l.Profiles...)
	l.Profiles[i] = p
	if e = s.activate(next); e == nil {
		if l.save() != nil {
			e = errors.New("配置保存失败")
		}
	}
	if e != nil {
		if old != nil && s.activate(old) != nil {
			s.fatal = true
			return errors.New("恢复原连接失败，正在退出")
		}
		return e
	}
	selected := 0
	if old != nil && s.lib.Active == i && s.group < len(old.groups) {
		for j, g := range next.groups {
			if g.Name() == old.groups[s.group].Name() {
				selected = j
			}
		}
	}
	s.revision++
	s.lib = l
	s.live = next
	s.group = selected
	s.delay = map[string]result{}
	if missing {
		s.note("已选节点不可用，已回到策略组默认选择。")
	}
	return nil
}
