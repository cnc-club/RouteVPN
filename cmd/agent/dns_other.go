//go:build !darwin

package main

import "routevpn/internal/tunnel"

// These platforms already manage DNS through the TUN core.
type bypassDNS struct{}

func (*bypassDNS) apply(*tunnel.LiveRules) bool { return true }
func (*bypassDNS) close()                       {}
