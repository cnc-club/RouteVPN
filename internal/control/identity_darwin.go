package control

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <launch.h>
#include <stdlib.h>

// LOCAL_PEERTOKEN identifies the actual process that opened this socket.
// A PID alone could have been recycled by the time we check its signature.
static int signingHash(int fd, unsigned char *out) {
    SecCodeRef code = NULL;
    CFDictionaryRef info = NULL;
    int ok = 0;
    if (fd == -1) {
        if (SecCodeCopySelf(kSecCSDefaultFlags, &code) != errSecSuccess) return 0;
    } else {
        audit_token_t token;
        socklen_t len = sizeof(token);
        if (getsockopt(fd, SOL_LOCAL, LOCAL_PEERTOKEN, &token, &len) || len != sizeof(token)) return 0;
        CFDataRef data = CFDataCreate(NULL, (const UInt8 *)&token, sizeof(token));
        const void *keys[] = { kSecGuestAttributeAudit };
        const void *values[] = { data };
        CFDictionaryRef attrs = CFDictionaryCreate(NULL, keys, values, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
        OSStatus status = SecCodeCopyGuestWithAttributes(NULL, attrs, kSecCSDefaultFlags, &code);
        CFRelease(attrs);
        CFRelease(data);
        if (status != errSecSuccess) return 0;
    }
    if (SecCodeCheckValidity(code, kSecCSDefaultFlags, NULL) == errSecSuccess &&
        SecCodeCopySigningInformation((SecStaticCodeRef)code, kSecCSDefaultFlags, &info) == errSecSuccess) {
        CFDataRef hash = (CFDataRef)CFDictionaryGetValue(info, kSecCodeInfoUnique);
        if (hash && CFDataGetLength(hash) == 20) {
            CFDataGetBytes(hash, CFRangeMake(0, 20), out);
            ok = 1;
        }
    }
    if (info) CFRelease(info);
    CFRelease(code);
    return ok;
}

static int launchSocket(void) {
    int *fds = NULL;
    size_t count = 0;
    if (launch_activate_socket("Session", &fds, &count)) return -1;
    int fd = count == 1 ? fds[0] : -1;
    free(fds);
    return fd;
}
*/
import "C"

import (
	"encoding/hex"
	"net"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func signingHash(fd int) string {
	var digest [20]byte
	if C.signingHash(C.int(fd), (*C.uchar)(&digest[0])) == 0 {
		return ""
	}
	return hex.EncodeToString(digest[:])
}

func (s service) allowed(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		ok = err == nil && int(cred.Uid) == s.uid && s.hash != "" && signingHash(int(fd)) == s.hash
	})
	return err == nil && ok
}

// launchd keeps the listening socket. Each worker handles one authenticated
// GUI session and dies after disconnect. No VPN process runs while idle.
func (s service) accept() (net.Conn, error) {
	fd := int(C.launchSocket())
	if fd < 0 {
		return nil, Denied
	}
	unix.CloseOnExec(fd)
	file := os.NewFile(uintptr(fd), "Session")
	listener, err := net.FileListener(file)
	file.Close()
	if err != nil {
		return nil, Denied
	}
	defer listener.Close()
	l, ok := listener.(*net.UnixListener)
	if !ok {
		return nil, Denied
	}
	l.SetUnlinkOnClose(false)
	l.SetDeadline(time.Now().Add(10 * time.Second))
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			return nil, Denied
		}
		if s.allowed(c) {
			c.SetWriteDeadline(time.Now().Add(2 * time.Second))
			_, err = c.Write([]byte{readyByte})
			c.SetWriteDeadline(time.Time{})
			if err == nil {
				return c, nil
			}
		}
		c.Close()
	}
}
