package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }
func lock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

func startCLI(args []string) error {
	if len(args) == 0 && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		return launchPrompt(os.Stdin, os.Stdout, execute)
	}
	return execute(args)
}

// Keep the Explorer console alive without starting a shell or evaluating user input.
func launchPrompt(in io.Reader, out io.Writer, dispatch func([]string) error) error {
	fmt.Fprintln(out, "启动菜单  ·  输入命令后按回车，不需要加 fccli。")
	fmt.Fprintln(out, "  import \"配置文件路径\"    导入本地文件，可将路径粘贴到这里")
	fmt.Fprintln(out, "  import --url            隐藏输入 HTTPS 订阅")
	fmt.Fprintln(out, "  profiles                查看已导入配置")
	fmt.Fprintln(out, "  proxy                   Windows 系统代理（仅当前用户）")
	fmt.Fprintln(out, "  start                   启动 TUN")
	fmt.Fprintln(out, "  ui proxy                系统代理 + 浏览器控制台")
	fmt.Fprintln(out, "  ui                      TUN + 浏览器控制台")
	fmt.Fprintln(out, "  help                    全部命令      exit  退出")
	if !elevated() {
		fmt.Fprintln(out, "当前为普通权限。启动 TUN 时请右键程序，选择“以管理员身份运行”。")
	}
	scanner := bufio.NewScanner(in)
	for {
		fmt.Fprint(out, "准备 > ")
		if !scanner.Scan() {
			return scanner.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// Prepend a program name so Windows treats quoted paths as normal arguments.
		parts, err := windows.DecomposeCommandLine("cli " + line)
		if err != nil || len(parts) < 2 {
			fmt.Fprintln(out, "无法识别命令。")
			continue
		}
		args := parts[1:]
		if strings.EqualFold(args[0], "fccli") {
			args = args[1:]
		}
		if len(args) == 0 {
			continue
		}
		args[0] = strings.ToLower(args[0])
		switch args[0] {
		case "exit", "quit":
			return nil
		case "version", "--version":
			fmt.Fprintln(out, "FlClash CLI v"+version)
			continue
		case "?":
			args[0] = "help"
		case "import", "check":
			if len(args) > 1 && args[1] != "--url" {
				args[1] = configPath(args[1])
			}
		case "start", "proxy", "restore", "probe", "ui", "help", "--help", "profiles":
		default:
			fmt.Fprintln(out, "未知命令，输入 help 查看帮助。")
			continue
		}
		if err = dispatch(args); err != nil {
			fmt.Fprintln(out, "错误：", err)
			continue
		}
		if args[0] == "start" || args[0] == "proxy" || args[0] == "ui" {
			return nil
		}
	}
}

// An elevated Explorer launch may inherit System32 as its working directory.
func configPath(path string) string {
	if filepath.Base(path) != path {
		return path
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return path
	}
	exe, err := os.Executable()
	if err != nil {
		return path
	}
	return filepath.Join(filepath.Dir(exe), path)
}

func launchBrowser(url string) error {
	dir, e := windows.GetWindowsDirectory()
	if e != nil {
		return e
	}
	c := exec.Command(filepath.Join(dir, "explorer.exe"), url)
	if e = c.Start(); e != nil {
		return e
	}
	go c.Wait()
	return nil
}
