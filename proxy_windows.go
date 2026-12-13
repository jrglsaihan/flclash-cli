package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const internetSettings = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

type proxyBackup struct {
	Address string
	Enabled *uint32
	Server  *string
}

func readProxy(k registry.Key) (p proxyBackup, err error) {
	n, kind, e := k.GetIntegerValue("ProxyEnable")
	if e == nil && kind == registry.DWORD {
		v := uint32(n)
		p.Enabled = &v
	} else if !errors.Is(e, registry.ErrNotExist) {
		return p, errors.New("无法读取系统代理开关")
	}
	v, kind, e := k.GetStringValue("ProxyServer")
	if e == nil && kind == registry.SZ {
		p.Server = &v
	} else if !errors.Is(e, registry.ErrNotExist) {
		return p, errors.New("无法读取原代理地址")
	}
	return p, nil
}
func notifyProxy() error {
	fn := windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")
	if e := fn.Find(); e != nil {
		return e
	}
	for _, option := range []uintptr{39, 37} {
		if ok, _, e := fn.Call(0, option, 0, 0); ok == 0 {
			return e
		}
	}
	return nil
}
func removeValue(k registry.Key, name string) error {
	e := k.DeleteValue(name)
	if errors.Is(e, registry.ErrNotExist) {
		return nil
	}
	return e
}
func restoreKey(k registry.Key, old proxyBackup) error {
	now, e := readProxy(k)
	if e != nil {
		return e
	}
	// A later manual change belongs to the user.
	if now.Server == nil || *now.Server != old.Address {
		return nil
	}
	if now.Enabled != nil && *now.Enabled == 1 {
		if old.Enabled == nil {
			e = removeValue(k, "ProxyEnable")
		} else {
			e = k.SetDWordValue("ProxyEnable", *old.Enabled)
		}
		if e != nil {
			return e
		}
	}
	if old.Server == nil {
		return removeValue(k, "ProxyServer")
	}
	return k.SetStringValue("ProxyServer", *old.Server)
}
func backupPath(dir string) string { return filepath.Join(dir, "proxy-recovery.json") }
func recoverProxy(dir string) error {
	path := backupPath(dir)
	data, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return nil
	}
	var old proxyBackup
	if e != nil || json.Unmarshal(data, &old) != nil {
		return errors.New("请检查系统代理设置，恢复记录无法读取")
	}
	host, port, e := net.SplitHostPort(old.Address)
	n, _ := strconv.Atoi(port)
	if e != nil || host != "127.0.0.1" || n < 1 || n > 65535 {
		return errors.New("系统代理恢复记录无效")
	}
	k, e := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if e = restoreKey(k, old); e != nil {
		return e
	}
	if e = notifyProxy(); e != nil {
		return e
	}
	return os.Remove(path)
}
func enableProxy(dir string) (func(), error) {
	k, e := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE|registry.SET_VALUE)
	if e != nil {
		return nil, errors.New("无法访问当前用户的系统代理设置")
	}
	defer k.Close()
	old, e := readProxy(k)
	if e != nil {
		return nil, e
	}
	l, e := localListener()
	if e != nil {
		return nil, errors.New("无法打开本地代理端口")
	}
	old.Address = l.Address()
	b, _ := json.Marshal(old)
	f, e := os.OpenFile(backupPath(dir), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		l.Close()
		return nil, errors.New("无法创建系统代理恢复记录")
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		l.Close()
		os.Remove(backupPath(dir))
		return nil, errors.New("系统代理设置备份失败")
	}
	cleanup := func() {
		if recoverProxy(dir) != nil {
			fmt.Fprintln(os.Stderr, "系统代理恢复失败，请运行 restore 重试并检查 Windows 代理设置。")
		}
		l.Close()
	}
	if e = k.SetStringValue("ProxyServer", l.Address()); e == nil {
		e = k.SetDWordValue("ProxyEnable", 1)
	}
	if e == nil {
		e = notifyProxy()
	}
	if e != nil {
		cleanup()
		return nil, errors.New("Windows 系统代理启用失败，请检查代理权限")
	}
	fmt.Println("当前用户系统代理", l.Address(), "，退出时恢复。")
	return cleanup, nil
}
