package main

import (
	"html"
	"os"
	"path/filepath"
	"strings"
)

const loginLabel = "local.routevpn.login"
const agentPrefix = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + loginLabel + `</string>
`

// Monterey loads this user job at the next GUI login. Never load it into
// the current session, which is already running RouteVPN.
func agentLogin(path, bundle string, action int) int {
	old, err := os.ReadFile(path)
	found := err == nil
	if found && !strings.HasPrefix(string(old), agentPrefix) || !found && !os.IsNotExist(err) {
		return -1
	}
	switch action {
	case -1:
		if found {
			return 1
		}
		return 0
	case 0:
		if found && os.Remove(path) != nil {
			return -1
		}
		return 0
	case 1:
		if !filepath.IsAbs(bundle) || filepath.Ext(bundle) != ".app" {
			return -1
		}
	default:
		return -1
	}
	job := agentPrefix + `<key>LimitLoadToSessionType</key><string>Aqua</string>
<key>ProgramArguments</key><array><string>/usr/bin/open</string><string>` +
		html.EscapeString(bundle) + `</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return -1
	}
	f, err := os.CreateTemp(dir, ".routevpn-*")
	if err != nil {
		return -1
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(job)
	if f.Close() != nil || err != nil || os.Rename(f.Name(), path) != nil {
		return -1
	}
	return 1
}
