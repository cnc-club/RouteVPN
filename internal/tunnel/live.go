package tunnel

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const domainTag = "bypass-domains"
const addressTag = "bypass-networks"

// Only the worker picks the directory. It is never supplied by the UI.
// No credentials or complete core configuration are written here.
type LiveRules struct {
	dir        string
	domains    []string
	controller Probe
	dual       bool
}

// EnableRefresh is called only by the desktop worker, before Build.
func (r *LiveRules) EnableRefresh(endpoint Probe) { r.controller = endpoint }
func (r *LiveRules) DualStack() bool              { return r.dual }

func NewLiveRules(dir string, rules []string) (*LiveRules, error) {
	r := &LiveRules{dir: dir}
	if err := r.Update(rules); err != nil {
		return nil, err
	}
	return r, nil
}

func splitRules(rules []string) (domains, cidrs []string) {
	for _, s := range rules {
		if ip, e := netip.ParseAddr(s); e == nil {
			cidrs = append(cidrs, netip.PrefixFrom(ip, ip.BitLen()).String())
		} else if strings.Contains(s, "/") {
			cidrs = append(cidrs, s)
		} else {
			domains = append(domains, strings.TrimPrefix(s, "*"))
		}
	}
	return
}

func (r *LiveRules) path(tag string) string { return filepath.Join(r.dir, tag+".json") }

func (r *LiveRules) sets() []object {
	var sets []object
	for _, tag := range []string{domainTag, addressTag} {
		sets = append(sets, object{"tag": tag, "type": "local", "format": "source", "path": r.path(tag)})
	}
	return sets
}

func (r *LiveRules) Build(req Request, probe Probe) ([]byte, error) {
	return makeConfig(req, probe, runtime.GOOS == "windows", routeSource, r)
}

// Stage both sets before changing either. sing-box watches the filenames
// for atomic replacements, including transitions to and from an empty list.
func (r *LiveRules) Update(lines []string) error {
	valid, err := Rules(lines)
	if err != nil {
		return err
	}
	domains, addresses := splitRules(valid)
	for _, set := range []struct {
		tag, key string
		values   []string
	}{
		{domainTag, "domain_suffix", domains}, {addressTag, "ip_cidr", addresses},
	} {
		items := []object{}
		if len(set.values) > 0 {
			items = append(items, object{set.key: set.values})
		}
		body, err := json.Marshal(object{"version": 3, "rules": items})
		if err != nil {
			return err
		}
		path := r.path(set.tag) + ".next"
		defer os.Remove(path)
		if err := os.WriteFile(path, body, 0600); err != nil {
			return err
		}
	}
	for _, tag := range []string{domainTag, addressTag} {
		path := r.path(tag)
		if err := os.Rename(path+".next", path); err != nil {
			return err
		}
	}
	r.domains = domains
	return nil
}

// DNSDomains lists the suffixes a split DNS resolver needs. A resolver for
// *.example.org also receives queries for the apex, but the core still
// applies the original wildcard when deciding which addresses to bypass.
func (r *LiveRules) DNSDomains() []string {
	names := make([]string, 0, len(r.domains))
	seen := make(map[string]bool, len(r.domains))
	for _, suffix := range r.domains {
		name := strings.TrimPrefix(suffix, ".")
		if name != "" && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	return slices.DeleteFunc(names, func(name string) bool {
		for {
			_, parent, ok := strings.Cut(name, ".")
			if !ok || seen[parent] {
				return ok
			}
			name = parent
		}
	})
}
