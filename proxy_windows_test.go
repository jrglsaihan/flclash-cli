package main

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
	"testing"
	"time"
)

func TestRestoreWindowsProxy(t *testing.T) {
	path := fmt.Sprintf("Software\\FlClashTest-%d", time.Now().UnixNano())
	k, _, e := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if e != nil {
		t.Fatal(e)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, path)
	defer k.Close()
	for _, original := range []string{"", "previous.example:1234"} {
		if original != "" {
			k.SetStringValue("ProxyServer", original)
			k.SetDWordValue("ProxyEnable", 0)
		}
		old, e := readProxy(k)
		if e != nil {
			t.Fatal(e)
		}
		old.Address = "127.0.0.1:34567"
		k.SetStringValue("ProxyServer", old.Address)
		k.SetDWordValue("ProxyEnable", 1)
		if e = restoreKey(k, old); e != nil {
			t.Fatal(e)
		}
		restored, e := readProxy(k)
		if e != nil {
			t.Fatal(e)
		}
		if original == "" && (restored.Server != nil || restored.Enabled != nil) {
			t.Fatal("created missing values")
		}
		if original != "" && (*restored.Server != original || *restored.Enabled != 0) {
			t.Fatal("did not restore")
		}
		k.SetStringValue("ProxyServer", "new.example:9999")
		if e = restoreKey(k, old); e != nil {
			t.Fatal(e)
		}
		now, _ := readProxy(k)
		if *now.Server != "new.example:9999" {
			t.Fatal("overrode later manual change")
		}
	}
}
