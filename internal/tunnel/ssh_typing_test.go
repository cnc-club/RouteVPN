package tunnel

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A loopback-only echo server. Each route has its own ephemeral host key.
// It cannot run a shell, forward ports or access the user's SSH configuration.
func sshFixture(t *testing.T, name string) (int, ssh.PublicKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	conf := &ssh.ServerConfig{NoClientAuth: true, ServerVersion: "SSH-2.0-" + name}
	conf.AddHostKey(signer)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go echoSSH(conn, conf)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, signer.PublicKey()
}

func echoSSH(conn net.Conn, conf *ssh.ServerConfig) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	s, channels, requests, err := ssh.NewServerConn(conn, conf)
	if err != nil {
		return // The greeting-only test disconnects before the handshake.
	}
	defer s.Close()
	go ssh.DiscardRequests(requests)
	ch, ok := <-channels
	if !ok || ch.ChannelType() != "session" {
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	go ssh.DiscardRequests(reqs)
	io.Copy(stream, stream)
}

func sshTyping(t *testing.T, conn net.Conn, address string, key ssh.PublicKey, duringIdle ...func()) {
	t.Helper()
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	c, incoming, requests, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{
		User: "loopback", HostKeyCallback: ssh.FixedHostKey(key),
	})
	if err != nil {
		t.Fatalf("SSH handshake %s: %v", address, err)
	}
	client := ssh.NewClient(c, incoming, requests)
	defer client.Close()
	stream, reqs, err := client.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	go ssh.DiscardRequests(reqs)
	var worst time.Duration
	for i, char := range []byte("short input after idle") {
		if i == 6 {
			for _, change := range duringIdle {
				change()
			}
			time.Sleep(1200 * time.Millisecond)
		}
		start := time.Now()
		conn.SetDeadline(start.Add(time.Second))
		if _, err = stream.Write([]byte{char}); err != nil {
			t.Fatal(err)
		}
		var echo [1]byte
		if _, err = io.ReadFull(stream, echo[:]); err != nil || echo[0] != char {
			t.Fatalf("SSH echo %s byte %d: %v", address, i, err)
		}
		// The SSH transport keeps reading even when the simulated user pauses.
		conn.SetDeadline(time.Time{})
		worst = max(worst, time.Since(start))
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("SSH %s worst single-byte echo including after idle: %v", address, worst)
}
