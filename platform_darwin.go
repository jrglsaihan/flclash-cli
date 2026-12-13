package main

import (
	"golang.org/x/sys/unix"
	"os"
)

func elevated() bool        { return os.Geteuid() == 0 }
func lock(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }

func startCLI(args []string) error { return execute(args) }
