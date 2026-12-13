package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

const controls = `status       连接状态             nodes        当前组的节点
groups       列出策略组           group N      查看第 N 组
test         测试当前组延迟       use N        选择第 N 个节点
profiles     配置列表             switch N     启用第 N 份配置
update       刷新当前订阅         traffic      即时速率与累计流量
logs         最近操作             exit         断开并退出`

func index(str string, n int) (int, error) {
	x, err := strconv.Atoi(str)
	if err != nil || x < 1 || x > n {
		return 0, errors.New("请输入列表内的编号")
	}
	return x - 1, nil
}
func (s *session) groupNow() outboundgroup.ProxyGroup {
	if len(s.live.groups) == 0 {
		return nil
	}
	return s.live.groups[s.group]
}
func traffic() {
	up, down := statistic.DefaultManager.Now()
	u, d := statistic.DefaultManager.Total()
	fmt.Printf("上传  %.1f KiB/s  (%.2f MiB)    下载  %.1f KiB/s  (%.2f MiB)\n", float64(up)/1024, float64(u)/(1<<20), float64(down)/1024, float64(d)/(1<<20))
}
func (s *session) status() {
	fmt.Printf("TUN 已连接  ·  规则模式  ·  %s  ·  %s\n", clean(s.current().Name), time.Since(s.since).Round(time.Second))
	if g := s.groupNow(); g != nil {
		fmt.Printf("策略组  %s  →  %s%s\n", clean(g.Name()), clean(g.Now()), s.latency(g.Now()))
	}
	traffic()
}
func (s *session) latency(n string) string {
	if v, ok := s.delay[n]; ok {
		if v == 0 {
			return "  超时或不可用"
		}
		return fmt.Sprintf("  %d ms", v)
	}
	return ""
}
func (s *session) show(proxies []C.Proxy) {
	selected := s.groupNow().Now()
	for i, p := range proxies {
		mark := " "
		if p.Name() == selected {
			mark = "*"
		}
		fmt.Printf("%s %d  %s%s\n", mark, i+1, clean(p.Name()), s.latency(p.Name()))
	}
}
func (s *session) measure(ctx context.Context, ps []C.Proxy) {
	fmt.Println("正在测试当前组…")
	results := make([]uint16, len(ps))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(len(ps), 6) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
				ms, e := ps[i].URLTest(timeout, C.DefaultTestURL, nil)
				cancel()
				if e == nil {
					results[i] = max(1, ms)
				}
			}
		}()
	}
	for i := range ps {
		if ctx.Err() != nil {
			break
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for i, p := range ps {
		s.delay[p.Name()] = results[i]
	}
	s.show(ps)
}
func (s *session) selectNode(n string) error {
	g := s.groupNow()
	sel, ok := g.(outboundgroup.SelectAble)
	if !ok {
		return errors.New("当前组不支持手动选择")
	}
	ps := g.Proxies()
	i, e := index(n, len(ps))
	if e != nil {
		return e
	}
	before := g.Now()
	name := ps[i].Name()
	if sel.Set(name) != nil {
		return errors.New("节点已不可用，请刷新列表")
	}
	p := s.current()
	p.Choices = maps.Clone(p.Choices)
	if p.Choices == nil {
		p.Choices = map[string]string{}
	}
	p.Choices[g.Name()] = name
	old := s.current()
	s.lib.Profiles[s.lib.Active] = p
	if s.lib.save() != nil {
		s.lib.Profiles[s.lib.Active] = old
		sel.ForceSet(before)
		return errors.New("节点选择保存失败")
	}
	s.note("已切换节点，新连接按所选策略处理。")
	s.status()
	return nil
}
func (s *session) load(ctx context.Context, i int, manual bool) error {
	p := s.lib.Profiles[i]
	if manual && p.Source == "" {
		return errors.New("本地配置没有订阅网址")
	}
	if p.Source != "" && (manual || time.Since(p.Updated) >= refresh) {
		data, e := download(ctx, p.Source)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e == nil {
			candidate := p
			candidate.Data = data
			candidate.Updated = time.Now()
			e = s.commit(i, candidate)
		}
		if e == nil {
			s.note("订阅已更新并生效。")
			return nil
		}
		if s.fatal {
			return e
		}
		s.note(e.Error() + "，保留上次可用配置。")
		if manual {
			return nil
		}
	}
	return s.commit(i, p)
}
func (s *session) command(ctx context.Context, line string) error {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	arg := ""
	if len(fields) == 2 {
		arg = fields[1]
	}
	switch fields[0] {
	case "help", "?":
		fmt.Println(controls)
	case "status":
		s.status()
	case "traffic":
		traffic()
	case "logs":
		fmt.Println(strings.Join(s.events, "\n"))
	case "profiles":
		s.lib.list()
	case "groups":
		for i, g := range s.live.groups {
			fmt.Printf("%d  %s  →  %s\n", i+1, clean(g.Name()), clean(g.Now()))
		}
	case "group":
		i, e := index(arg, len(s.live.groups))
		if e != nil {
			return e
		}
		s.group = i
		s.status()
	case "nodes", "test", "use":
		g := s.groupNow()
		if g == nil {
			return errors.New("当前配置没有策略组")
		}
		switch fields[0] {
		case "nodes":
			s.show(g.Proxies())
		case "test":
			s.measure(ctx, g.Proxies())
		case "use":
			return s.selectNode(arg)
		}
	case "switch":
		i, e := index(arg, len(s.lib.Profiles))
		if e != nil {
			return e
		}
		if e = s.load(ctx, i, false); e != nil {
			return e
		}
		s.note("已切换配置。")
		s.status()
	case "update":
		return s.load(ctx, s.lib.Active, true)
	default:
		return errors.New("未知命令，输入 help 查看帮助")
	}
	return nil
}
func (s *session) console(ctx context.Context) error {
	s.since = time.Now()
	s.note("虚拟网卡已启动。输入 help 查看命令，Ctrl+C 断开。")
	s.status()
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			select {
			case lines <- strings.TrimSpace(scanner.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	// A one-shot timer avoids polling and follows the active profile.
	var retry time.Time
	for {
		var timer *time.Timer
		var due <-chan time.Time
		p := s.current()
		if p.Source != "" {
			at := p.Updated.Add(refresh)
			if retry.After(at) {
				at = retry
			}
			timer = time.NewTimer(time.Until(at))
			due = timer.C
		}
		fmt.Print("> ")
		var e error
		previous := s.lib.Active
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-lines:
			if timer != nil {
				timer.Stop()
			}
			if !ok || line == "exit" || line == "quit" {
				return nil
			}
			e = s.command(ctx, line)
		case <-due:
			fmt.Println()
			e = s.load(ctx, s.lib.Active, true)
		}
		if e != nil {
			s.note(e.Error())
		}
		if s.fatal {
			return errors.New("连接已停止")
		}
		if s.lib.Active != previous || s.current().Updated != p.Updated {
			retry = time.Time{}
		}
		if time.Since(s.current().Updated) >= refresh && retry.Before(time.Now()) {
			retry = time.Now().Add(time.Hour)
		}
	}
}
