package control

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
)

const workerFlag = "--windows-service="

// The service command line contains only the installing user's SID and
// a pinned hash of the approved desktop binary. StartService accepts one
// random pipe suffix. Neither channel accepts paths, commands or a profile.
type serviceOwner struct{ sid, desktop string }

func lowerHex(value string, length int) bool {
	return len(value) == length && strings.Trim(value, "0123456789abcdef") == ""
}

func (o serviceOwner) name() string {
	sum := sha256.Sum256([]byte(o.sid))
	return fmt.Sprintf("RouteVPN-%x", sum[:10])
}

func (o serviceOwner) argument() string { return workerFlag + o.sid + ":" + o.desktop }

func parseOwner(arg string) (serviceOwner, bool) {
	value, ok := strings.CutPrefix(arg, workerFlag)
	sid, hash, found := strings.Cut(value, ":")
	if !ok || !found || !lowerHex(hash, 64) || len(sid) > 184 || !strings.HasPrefix(sid, "S-1-") {
		return serviceOwner{}, false
	}
	parts := strings.Split(sid[4:], "-")
	if len(parts) < 2 || len(parts) > 16 {
		return serviceOwner{}, false
	}
	for i, part := range parts {
		bits := 32
		if i == 0 {
			bits = 48
		}
		n, err := strconv.ParseUint(part, 10, bits)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return serviceOwner{}, false
		}
	}
	return serviceOwner{sid, hash}, true
}

func (o serviceOwner) validStart(args []string) bool {
	return len(args) == 2 && strings.EqualFold(args[0], o.name()) && lowerHex(args[1], 48)
}

func (o serviceOwner) validDir(name string) bool {
	suffix, ok := strings.CutPrefix(name, o.name()+"-")
	return ok && lowerHex(suffix, 24)
}
