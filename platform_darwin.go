package main

import (
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"strconv"
)

func elevated() bool        { return os.Geteuid() == 0 }
func lock(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }

func startCLI(args []string) error { return execute(args) }

func launchBrowser(url string) error {
	cmd := exec.Command("/usr/bin/open", url)
	if os.Geteuid() == 0 {
		uid, e := strconv.Atoi(os.Getenv("SUDO_UID"))
		if e != nil || uid <= 0 {
			return errors.New("缺少桌面用户")
		}
		cmd = exec.Command("/usr/bin/sudo", "-H", "-u", fmt.Sprintf("#%d", uid), "/usr/bin/open", url)
	}
	return cmd.Run()
}
