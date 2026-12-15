package control

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

var AgentSHA string // injected by the build
var Denied = errors.New("Подключение отменено или системе не удалось запустить сетевой модуль.")
var Damaged = errors.New("Файлы приложения изменены или неполны. Откройте исходную сборку RouteVPN.")

func Token() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func Sibling(file string) string {
	self, _ := os.Executable()
	return filepath.Join(filepath.Dir(self), file)
}

func Verify(file, expected string) error {
	digest, err := fileHash(file)
	if err != nil || digest != expected {
		return Damaged
	}
	return nil
}

func fileHash(file string) (string, error) {
	f, e := os.Open(file)
	if e != nil {
		return "", Damaged
	}
	defer f.Close()
	return readerHash(f)
}

func readerHash(f io.Reader) (string, error) {
	h := sha256.New()
	if _, e := io.Copy(h, f); e != nil {
		return "", Damaged
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// Closing the GUI's connection also tells the worker to tear down the TUN
// when the desktop process crashes or the user logs out.
func accept(ctx context.Context, l net.Listener, worker <-chan error, trusted func(net.Conn) bool) (net.Conn, error) {
	defer l.Close()
	type result struct {
		conn net.Conn
		err  error
	}
	accepted := make(chan result)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		c, e := l.Accept()
		select {
		case accepted <- result{c, e}:
		case <-stop:
			if c != nil {
				c.Close()
			}
		}
	}()
	select {
	case a := <-accepted:
		if a.err != nil {
			return nil, Denied
		}
		if !trusted(a.conn) {
			a.conn.Close()
			return nil, Denied
		}
		return a.conn, nil
	case <-worker:
		return nil, Denied
	case <-ctx.Done():
		return nil, Denied
	case <-time.After(2 * time.Minute):
		return nil, Denied
	}
}
