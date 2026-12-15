//go:build linux && !android

package control

import (
	"net"
	"os"
	"testing"
)

func TestLinuxSocketOwner(t *testing.T) {
	address := socketPrefix + Token()
	ln, e := net.Listen("unix", address)
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	client, e := net.Dial("unix", address)
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	conn, e := ln.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	uid := uint32(os.Geteuid())
	if !peer(conn, uid) || !peer(client, uid) || peer(conn, uid+1) {
		t.Fatal("invalid peer credentials")
	}
	if _, e = Dial("/tmp/example"); e == nil {
		t.Fatal("accepted a path instead of a private socket")
	}
}
