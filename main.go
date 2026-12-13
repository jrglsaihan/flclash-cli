package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/log"
)

const version = "1.1.0"
const notice = "本软件仅供学习交流，禁止用于任何违法活动。使用者须遵守适用法律，并自行承担使用所产生的责任及法律纠纷。在法律允许的范围内，作者不承担相关责任。"
const help = `用法  flclash-cli <命令>
  import 文件路径 [名称]   导入本地 Clash YAML 并选中
  import --url [名称]      隐藏输入 HTTPS 订阅并选中
  check 文件路径           校验 YAML，不保存配置或启动网卡
  profiles                 查看本机配置
  start [编号]             前台启动 TUN，默认使用上次选中的配置
  proxy [编号]             Windows 当前用户系统代理，退出时恢复
  restore                  Windows 异常退出后恢复系统代理
  probe [编号]             不启动 TUN 或系统代理，测试当前组
  ui proxy [编号]          Windows 启动系统代理并打开网页
  ui [编号]                启动 TUN 并打开本机网页，连接后也可输入 ui
  version                  显示版本
  help                     显示帮助

请仅导入可信来源。macOS 的导入与启动统一使用 sudo -H，
Windows 请使用同一账户的管理员 PowerShell。
连接中可用命令：`

func run(args []string) error {
	log.SetLevel(log.SILENT)
	fmt.Printf("FlClash CLI v%s  ·  Mihomo fea29264f541\n%s\n\n", version, notice)
	return startCLI(args)
}
func execute(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(help)
		fmt.Println(controls)
		return nil
	}
	if args[0] == "version" || args[0] == "--version" {
		return nil
	}
	withUI := args[0] == "ui"
	if withUI && len(args) > 1 && args[1] == "proxy" {
		args = args[1:]
	}
	base, e := os.UserConfigDir()
	if e != nil {
		return errors.New("找不到用户配置目录")
	}
	dir := filepath.Join(base, "flclash-cli")
	if args[0] == "check" && len(args) == 2 {
		tmp, err := os.MkdirTemp("", "flclash-check-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		C.SetHomeDir(tmp)
		data, err := local(args[1])
		if err != nil {
			return err
		}
		if _, err = parse(data); err != nil {
			return err
		}
		fmt.Println("配置通过内核解析。")
		return nil
	}
	if (args[0] == "start" || args[0] == "ui") && !elevated() {
		return errors.New("启动 TUN 需要管理员权限。Mac 请使用 sudo -H，Windows 请使用管理员 PowerShell")
	}
	if e = os.MkdirAll(filepath.Join(dir, "core"), 0700); e != nil {
		return errors.New("无法创建本地配置目录")
	}
	C.SetHomeDir(filepath.Join(dir, "core"))
	if args[0] != "profiles" {
		f, e := os.OpenFile(filepath.Join(dir, "session.lock"), os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return errors.New("无法打开会话锁")
		}
		defer f.Close()
		if lock(f) != nil {
			return errors.New("当前账户已有进程运行，请先退出再操作")
		}
		if args[0] == "proxy" || args[0] == "restore" || args[0] == "start" || args[0] == "ui" {
			if e = recoverProxy(dir); e != nil {
				return errors.New("恢复代理设置失败，请检查当前用户的 Windows 代理设置")
			}
		}
		if args[0] == "restore" {
			fmt.Println("系统代理恢复检查完成。")
			return nil
		}
	}
	l, e := readLibrary(filepath.Join(dir, "profiles.json"))
	if e != nil {
		return e
	}
	if args[0] == "profiles" {
		l.list()
		return nil
	}
	if args[0] == "import" {
		return l.add(context.Background(), args[1:])
	}
	if (args[0] != "start" && args[0] != "proxy" && args[0] != "probe" && args[0] != "ui") || len(args) > 2 {
		return errors.New("命令不正确，输入 help 查看帮助")
	}
	if len(l.Profiles) == 0 {
		return errors.New("请先用同一账户及权限运行 import")
	}
	i := l.Active
	if len(args) == 2 {
		i, e = index(args[1], len(l.Profiles))
		if e != nil {
			return e
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	defer executor.Shutdown()
	s := session{lib: l, activate: apply, mode: "TUN"}
	if args[0] == "proxy" || args[0] == "probe" {
		s.mode = "系统代理"
		s.activate = func(p *prepared) error {
			p.cfg.General.Tun.Enable = false
			executor.ApplyConfig(p.cfg, true)
			return nil
		}
	}
	if args[0] == "probe" {
		fmt.Println("仅测试缓存配置中的节点，不更改网络设置。")
		p, err := parse(l.Profiles[i].Data)
		if err != nil {
			return err
		}
		if err = p.stage(); err != nil {
			return err
		}
		p.restore(l.Profiles[i].Choices)
		if err = s.activate(p); err != nil {
			return err
		}
		s.live = p
		s.delay = make(map[string]result)
		return s.command(ctx, "test")
	}
	if e = s.load(ctx, i, false); e != nil {
		return e
	}
	if args[0] == "proxy" {
		cleanup, err := enableProxy(dir)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	s.since = time.Now()
	defer s.closeUI()
	if withUI {
		if err := s.openUI(ctx); err != nil {
			return err
		}
	}
	return s.console(ctx)
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "错误：", e)
		os.Exit(1)
	}
}
