// The Android APK runs this PIE from its installed native library
// directory. The two anonymous pipes carry length-prefixed IP packets
// and control messages. No localhost server or keys in process arguments.
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"routevpn/internal/tunnel"
	"routevpn/mobile/engine"
	"strings"
	"sync"
)

var input = bufio.NewReaderSize(os.Stdin, 65536)
var writeMu sync.Mutex

func read(limit uint32) []byte {
	var n uint32
	if binary.Read(input, binary.BigEndian, &n) != nil || n == 0 || n > limit {
		return nil
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(input, b); err != nil {
		return nil
	}
	return b
}
func send(b []byte) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	buf := make([]byte, len(b)+4)
	binary.BigEndian.PutUint32(buf, uint32(len(b)))
	copy(buf[4:], b)
	_, err := os.Stdout.Write(buf)
	return err
}
func main() {
	if len(os.Args) != 2 {
		return
	}
	if os.Args[1] == "rules" {
		raw := read(512 << 10)
		if raw == nil {
			return
		}
		rules, err := tunnel.ExtractRules(string(raw))
		if err != nil {
			_ = send(append([]byte{3}, err.Error()...))
		} else {
			_ = send(append([]byte{1}, strings.Join(rules, "\n")...))
		}
		return
	}
	var c engine.Config
	if json.Unmarshal(read(1<<20), &c) != nil || c.Validate() != nil {
		_ = send([]byte{3})
		return
	}
	if os.Args[1] == "check" {
		_ = send([]byte{1})
		return
	}
	if os.Args[1] != "run" && os.Args[1] != "connect" {
		return
	}
	e, err := engine.Start(c, os.Getenv("TMPDIR"))
	if err != nil {
		_ = send([]byte{4})
		return
	}
	defer e.Close()
	if os.Args[1] == "connect" && !e.CheckSite() {
		_ = send([]byte{6})
		return
	}
	if send([]byte{1}) != nil {
		return
	}
	go func() {
		for {
			p := e.Output()
			if len(p) == 0 || send(p) != nil {
				return
			}
		}
	}()
	for {
		b := read(1 << 20)
		if len(b) == 0 {
			return
		}
		if len(b) == 1 && b[0] == 7 {
			go func() { _ = send([]byte{7, byte(e.Refresh())}) }()
		} else if b[0] == 0 {
			code := byte(2)
			if e.Update(string(b[1:])) != nil {
				code = 5
			}
			if send([]byte{code}) != nil {
				return
			}
		} else {
			e.Input(b)
		}
	}
}
