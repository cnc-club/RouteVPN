package main

/*
#cgo LDFLAGS: -framework SystemConfiguration -framework Foundation
#include <SystemConfiguration/SystemConfiguration.h>
#include <stdlib.h>
SCDynamicStoreRef addResolver(const char *server, const char *domains);
static void releaseResolver(SCDynamicStoreRef store) { CFRelease(store); }
*/
import "C"

import (
	"strings"
	"unsafe"

	"routevpn/internal/tunnel"
)

// On macOS, a LAN resolver can be reached over a more specific route
// than the TUN. SSH sends no hostname after the system DNS lookup.
type bypassDNS struct {
	store C.SCDynamicStoreRef
}

func (d *bypassDNS) apply(live *tunnel.LiveRules) bool {
	domains := live.DNSDomains()
	if len(domains) == 0 {
		d.close()
		return true
	}
	addr := tunnel.DeviceDNS()
	if addr == "" {
		return false
	}
	server := C.CString(addr)
	defer C.free(unsafe.Pointer(server))
	names := C.CString(strings.Join(domains, "\n"))
	defer C.free(unsafe.Pointer(names))
	// Keep the previous resolver alive if registering the new one fails.
	next := C.addResolver(server, names)
	if next == 0 {
		return false
	}
	d.close()
	d.store = next
	return true
}

func (d *bypassDNS) close() {
	if d.store != 0 {
		C.releaseResolver(d.store)
		d.store = 0
	}
}
