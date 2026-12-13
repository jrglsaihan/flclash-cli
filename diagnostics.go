package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

type result struct {
	MS     uint16
	Reason string
}
type measurement struct {
	Name      string
	Result    result
	Completed string
}

func failureReason(e error) string {
	if e == nil {
		return ""
	}
	// Winsock errors use OS-specific codes even on localized Windows systems.
	var code syscall.Errno
	if errors.As(e, &code) {
		switch code {
		case 10061:
			return "连接被拒绝"
		case 10060:
			return "连接超时"
		case 10051, 10065:
			return "网络不可达"
		case 10054:
			return "连接被重置"
		case 10049:
			return "网卡绑定失败"
		}
	}
	var dns *net.DNSError
	var n net.Error
	v := strings.ToLower(e.Error())
	switch {
	case errors.Is(e, context.Canceled):
		return "测试已取消"
	case errors.As(e, &dns) || strings.Contains(v, "no such host") || strings.Contains(v, "couldn't find ip") || strings.Contains(v, "dns resolve"):
		return "DNS 解析失败"
	case errors.Is(e, syscall.ECONNREFUSED) || strings.Contains(v, "connection refused") || strings.Contains(v, "actively refused"):
		return "连接被拒绝"
	case errors.Is(e, syscall.ENETUNREACH) || errors.Is(e, syscall.EHOSTUNREACH) || strings.Contains(v, "unreachable") || strings.Contains(v, "no route"):
		return "网络不可达"
	case strings.Contains(v, "certificate") || strings.Contains(v, "x509:"):
		return "证书校验失败"
	case strings.Contains(v, "tls:") || strings.Contains(v, "handshake"):
		return "握手失败"
	case strings.Contains(v, "interface") || strings.Contains(v, "bind:"):
		return "网卡绑定失败"
	case errors.Is(e, context.DeadlineExceeded) || (errors.As(e, &n) && n.Timeout()) || strings.Contains(v, "timed out") || strings.Contains(v, "timeout"):
		return "连接超时"
	case errors.Is(e, syscall.ECONNRESET) || strings.Contains(v, "reset by peer"):
		return "连接被重置"
	case strings.Contains(v, "authentication") || strings.Contains(v, "unauthorized"):
		return "认证失败"
	case strings.Contains(v, "eof"):
		return "对端关闭连接"
	default:
		return "请求失败"
	}
}
func measureAll(ctx context.Context, ps []C.Proxy, output chan<- measurement) {
	var wg sync.WaitGroup
	jobs := make(chan C.Proxy)
	successes := make(chan bool, len(ps))
	for range min(6, len(ps)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				limit, cancel := context.WithTimeout(ctx, 8*time.Second)
				ms, e := p.URLTest(limit, C.DefaultTestURL, nil)
				cancel()
				r := result{Reason: failureReason(e)}
				if e == nil {
					r.MS = max(1, ms)
					successes <- true
				}
				select {
				case output <- measurement{Name: p.Name(), Result: r}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	for _, p := range ps {
		select {
		case jobs <- p:
		case <-ctx.Done():
			close(jobs)
			return
		}
	}
	close(jobs)
	wg.Wait()
	msg := fmt.Sprintf("延迟测试完成，%d 项成功，%d 项失败。", len(successes), len(ps)-len(successes))
	select {
	case output <- measurement{Completed: msg}:
	case <-ctx.Done():
	}
}
func (s *session) measured(r measurement) {
	if r.Completed != "" {
		s.testing = false
		s.note(r.Completed)
		return
	}
	s.delay[r.Name] = r.Result
	if r.Result.Reason != "" {
		s.note("测试失败 · " + r.Result.Reason)
	}
}
func (s *session) beginTest(ctx context.Context, ps []C.Proxy, async bool) error {
	if s.testing {
		return errors.New("已有测试正在运行")
	}
	if len(ps) == 0 {
		return errors.New("没有可测试的节点")
	}
	s.testing = true
	s.tests = make(chan measurement, 8)
	target, _ := url.Parse(C.DefaultTestURL)
	s.note("测试目标 " + target.Hostname() + "，单项限时 8 秒。")
	for _, p := range ps {
		delete(s.delay, p.Name())
	}
	go measureAll(ctx, ps, s.tests)
	if async {
		return nil
	}
	for s.testing {
		select {
		case r := <-s.tests:
			s.measured(r)
		case <-ctx.Done():
			s.testing = false
			return ctx.Err()
		}
	}
	s.show(ps)
	return nil
}
