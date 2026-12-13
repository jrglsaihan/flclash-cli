package main

import "errors"

func recoverProxy(string) error { return nil }
func enableProxy(string) (func(), error) {
	return nil, errors.New("proxy 模式仅适用于 Windows，macOS 请使用 start")
}
