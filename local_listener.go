package main

import (
	"github.com/metacubex/mihomo/adapter/inbound"
	"github.com/metacubex/mihomo/listener/mixed"
	"github.com/metacubex/mihomo/tunnel"
	"net/netip"
)

// The FlClash fork expects the client to initialize listener access rules.
func localListener() (*mixed.Listener, error) {
	inbound.SetAllowedIPs([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	return mixed.New("127.0.0.1:0", tunnel.Tunnel)
}
