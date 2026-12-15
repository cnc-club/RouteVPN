package engine

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"routevpn/internal/tunnel"
	"testing"
	"time"
)

const fixture = "vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:443?security=tls&sni=example.com"

// This packet enters through the same API as VpnService/NEPacketTunnelFlow.
// The fake DNS answer is local. No real profile or OS routing changes.
func query() []byte {
	p := []byte{0x45, 0, 0, 0, 0, 1, 0, 0, 64, 17, 0, 0, 172, 29, 231, 1, 172, 29, 231, 2,
		0xa0, 0x77, 0, 53, 0, 0, 0, 0, 0x12, 0x34, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 4, 't', 'e', 's', 't', 7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 0, 0, 1, 0, 1}
	binary.BigEndian.PutUint16(p[2:], uint16(len(p)))
	binary.BigEndian.PutUint16(p[24:], uint16(len(p)-20))
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(p[i:]))
	}
	for sum>>16 != 0 {
		sum = sum&65535 + sum>>16
	}
	binary.BigEndian.PutUint16(p[10:], ^uint16(sum))
	return p
}
func TestMobilePacket(t *testing.T) {
	dir := t.TempDir()
	e, err := Start(Config{Profile: fixture}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if e.Update("not..valid") == nil {
		t.Fatal("invalid rule accepted")
	}
	if err = e.Update("test.example\n192.0.2.0/24"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	answer := make(chan []byte, 1)
	go func() { answer <- e.Output() }()
	e.Input(query())
	select {
	case b := <-answer:
		if len(b) < 40 || b[9] != 17 || !bytes.Equal(b[28:30], []byte{0x12, 0x34}) || !bytes.Contains(b[40:], []byte{198, 18}) {
			t.Fatalf("unexpected DNS response: %x", b)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no DNS answer")
	}
	e.Close()
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("worker retained state")
	}
}

func TestMobileDatagram(t *testing.T) {
	// gVisor does not forward a packet addressed to 127/8 from a TUN.
	// Give it a TEST-NET target. Only the test direct route maps that
	// target to a local UDP server, after matching the real rule set.
	dir := t.TempDir()
	live, err := tunnel.NewLiveRules(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	config, err := live.Build(tunnel.Request{Profile: fixture}, tunnel.Probe{})
	if err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	var opts object
	if err := json.Unmarshal(config, &opts); err != nil {
		t.Fatal(err)
	}
	for _, row := range opts["route"].(object)["rules"].([]any) {
		r := row.(object)
		if r["rule_set"] == "bypass-networks" {
			r["override_address"] = "127.0.0.1"
		}
	}
	b, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{device: newDevice(), dir: dir, live: live}
	defer e.Close()
	if err := e.boot(b); err != nil {
		t.Fatal(err)
	}
	answer := make(chan []byte, 1)
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetDeadline(time.Now().Add(3 * time.Second))
	if err = e.Update("192.0.2.0/24"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(450 * time.Millisecond)
	data := query()
	copy(data[16:20], []byte{192, 0, 2, 15})
	binary.BigEndian.PutUint16(data[22:], uint16(server.LocalAddr().(*net.UDPAddr).Port))
	data[10], data[11] = 0, 0
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(data[i:]))
	}
	for sum>>16 != 0 {
		sum = (sum & 65535) + (sum >> 16)
	}
	binary.BigEndian.PutUint16(data[10:], ^uint16(sum))
	e.Input(data)
	var received [128]byte
	n, remote, err := server.ReadFromUDP(received[:])
	if err != nil || !bytes.Equal(received[:n], data[28:]) {
		t.Fatalf("outbound: %v", err)
	}
	if _, err = server.WriteToUDP([]byte("echo-routevpn"), remote); err != nil {
		t.Fatal(err)
	}
	go func() { answer <- e.Output() }()
	select {
	case b := <-answer:
		if !bytes.HasSuffix(b, []byte("echo-routevpn")) {
			t.Fatal("unexpected reply")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no UDP reply")
	}
}
