//go:build darwin && cgo

package main

import "C"
import (
	"encoding/json"
	"sync"
	"unsafe"

	"routevpn/internal/tunnel"
	"routevpn/mobile/engine"
)

var session struct {
	sync.Mutex
	active   *engine.Engine
	sequence uint64
}

func parse(s *C.char) (engine.Config, bool) {
	var c engine.Config
	ok := json.Unmarshal([]byte(C.GoString(s)), &c) == nil && c.Validate() == nil
	return c, ok
}

//export RouteValidate
func RouteValidate(s *C.char) C.int {
	if _, ok := parse(s); ok {
		return 1
	}
	return 0
}

//export RouteRulesValid
func RouteRulesValid(s *C.char) C.int {
	text := C.GoString(s)
	if len(text) > 512*1024 {
		return 0
	}
	if _, err := tunnel.Rules([]string{text}); err == nil {
		return 1
	}
	return 0
}

//export RouteStart
func RouteStart(s, cache *C.char) C.ulonglong {
	c, ok := parse(s)
	if !ok {
		return 0
	}
	session.Lock()
	defer session.Unlock()
	if session.active != nil {
		return 0
	}
	e, err := engine.Start(c, C.GoString(cache))
	if err != nil {
		return 0
	}
	session.active = e
	session.sequence++
	return C.ulonglong(session.sequence)
}

func current(id C.ulonglong) *engine.Engine {
	session.Lock()
	defer session.Unlock()
	if uint64(id) != session.sequence {
		return nil
	}
	return session.active
}

//export RouteCheck
func RouteCheck(id C.ulonglong) C.int {
	if e := current(id); e != nil && e.CheckSite() {
		return 1
	}
	return 0
}

//export RouteInput
func RouteInput(id C.ulonglong, data unsafe.Pointer, n C.int) {
	if n <= 0 || n > 65535 {
		return
	}
	if e := current(id); e != nil {
		e.Input(unsafe.Slice((*byte)(data), int(n)))
	}
}

//export RouteRead
func RouteRead(id C.ulonglong, data unsafe.Pointer, size C.int) C.int {
	e := current(id)
	if e == nil || size < 65535 {
		return 0
	}
	packet := e.Output()
	if len(packet) == 0 || len(packet) > int(size) {
		return 0
	}
	return C.int(copy(unsafe.Slice((*byte)(data), int(size)), packet))
}

//export RouteUpdate
func RouteUpdate(id C.ulonglong, text *C.char) C.int {
	if e := current(id); e != nil && e.Update(C.GoString(text)) == nil {
		return 1
	}
	return 0
}

//export RouteRefresh
func RouteRefresh(id C.ulonglong) C.int {
	if e := current(id); e != nil {
		return C.int(e.Refresh())
	}
	return C.int(tunnel.RefreshCanceled)
}

//export RouteStop
func RouteStop(id C.ulonglong) {
	session.Lock()
	defer session.Unlock()
	if uint64(id) == session.sequence && session.active != nil {
		session.active.Close()
		session.active = nil
	}
}
func main() {}
