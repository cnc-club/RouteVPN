// Package tunnel parses portable profiles and constructs the only configurations
// the privileged worker is allowed to run. It never accepts raw sing-box JSON.
package tunnel

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

type object = map[string]any
type Profile struct {
	Kind, Name, Server string
	vpn                object
	dns, dns4          string
	v4only             bool
}

func Parse(s string) (Profile, error) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
	if len(s) > 65536 || strings.ContainsRune(s, 0) {
		return Profile{}, errors.New("Профиль повреждён или больше 64 КБ.")
	}
	if strings.HasPrefix(strings.ToLower(s), "vless://") {
		return vless(s)
	}
	if strings.HasPrefix(strings.ToLower(s), "[interface]") || strings.Contains(strings.ToLower(s), "\n[interface]") {
		return wireguard(s)
	}
	return Profile{}, errors.New("Вставьте ссылку vless:// или выберите файл WireGuard .conf. Ссылки на подписки и .ovpn не поддерживаются.")
}

var uuid = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")
var numeric = regexp.MustCompile("^[.0-9]+$")

func hostname(s string) string {
	if ip, err := netip.ParseAddr(s); err == nil && ip.Zone() == "" {
		return ip.String()
	}
	s, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.ToLower(s), "."))
	if err != nil || len(s) > 253 || numeric.MatchString(s) || s == "" {
		return ""
	}
	for _, label := range strings.Split(s, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
	}
	return s
}

func Name(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
	}
	return s
}

func vless(s string) (Profile, error) {
	var no Profile
	if strings.ContainsAny(s, "\r\n") {
		return no, errors.New("Добавьте по одной ссылке VLESS за раз.")
	}
	u, err := url.Parse(s)
	bad := errors.New("Проверьте ссылку VLESS. Нужны UUID, сервер, порт и параметры TLS.")
	if err != nil || u.User == nil || !uuid.MatchString(u.User.Username()) || (u.Path != "" && u.Path != "/") {
		return no, bad
	}
	if _, ok := u.User.Password(); ok {
		return no, bad
	}
	host := hostname(u.Hostname())
	port, e := strconv.Atoi(u.Port())
	if host == "" || e != nil || port < 1 || port > 65535 {
		return no, bad
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return no, bad
	}
	for _, v := range q {
		if len(v) > 1 || strings.ContainsAny(v[0], "\r\n\x00") {
			return no, bad
		}
	}
	if enc := q.Get("encryption"); enc != "" && enc != "none" {
		return no, errors.New("Для VLESS поддерживается только стандартное шифрование канала TLS или REALITY.")
	}
	if q.Get("allowInsecure") == "1" || q.Get("allowInsecure") == "true" || q.Get("insecure") == "1" {
		return no, errors.New("Профиль требует отключить проверку сертификата. Выберите другой профиль.")
	}
	security := strings.ToLower(q.Get("security"))
	if security != "tls" && security != "reality" {
		return no, errors.New("Нужна ссылка VLESS с TLS или REALITY.")
	}
	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("serverName")
	}
	if sni == "" && security == "tls" {
		sni = host
	}
	if hostname(sni) == "" {
		return no, errors.New("Проверьте имя сервера TLS (SNI).")
	}
	tls := object{"enabled": true, "server_name": hostname(sni)}
	fp := q.Get("fp")
	if security == "reality" {
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(q.Get("pbk"), "="))
		sid, er := hex.DecodeString(q.Get("sid"))
		if err != nil || len(raw) != 32 || er != nil || len(sid) > 8 {
			return no, errors.New("Проверьте публичный ключ и Short ID в ссылке REALITY.")
		}
		tls["reality"] = object{"enabled": true, "public_key": base64.RawURLEncoding.EncodeToString(raw), "short_id": q.Get("sid")}
		if fp == "" {
			fp = "chrome"
		}
	}
	if fp != "" {
		tls["utls"] = object{"enabled": true, "fingerprint": fp}
	}
	if val := q.Get("alpn"); val != "" {
		tls["alpn"] = strings.Split(val, ",")
	}
	vpn := object{"type": "vless", "tag": "vpn", "server": host, "server_port": port, "uuid": u.User.Username(), "tls": tls}
	switch q.Get("type") {
	case "", "tcp", "raw":
		if h := q.Get("headerType"); h != "" && h != "none" {
			return no, errors.New("Этот тип заголовков VLESS не поддерживается.")
		}
	case "ws":
		ws := object{"type": "ws", "path": q.Get("path")}
		if h := q.Get("host"); h != "" {
			ws["headers"] = object{"Host": h}
		}
		vpn["transport"] = ws
	case "grpc":
		vpn["transport"] = object{"type": "grpc", "service_name": q.Get("serviceName")}
	default:
		return no, errors.New("Для VLESS доступны TCP (RAW), WebSocket и gRPC.")
	}
	if flow := q.Get("flow"); flow != "" {
		if flow != "xtls-rprx-vision" || vpn["transport"] != nil {
			return no, errors.New("Поддерживается поток XTLS Vision поверх TCP.")
		}
		vpn["flow"] = flow
	}
	name := Name(u.Fragment)
	if name == "" {
		name = host
	}
	return Profile{Kind: "VLESS", Name: name, Server: host, vpn: vpn}, nil
}

func key(s string) bool {
	v, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(v) == 32
}
func wireguard(s string) (Profile, error) {
	var no Profile
	bad := errors.New("Проверьте файл WireGuard. Нужны один [Interface] и один [Peer] с ключами и адресом сервера.")
	section := ""
	fields := map[string]string{}
	peer := false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		switch strings.ToLower(line) {
		case "[interface]":
			if section != "" {
				return no, bad
			}
			section = "interface"
			continue
		case "[peer]":
			if peer || section != "interface" {
				return no, bad
			}
			peer = true
			section = "peer"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if !ok || section == "" || v == "" {
			return no, bad
		}
		switch section + "/" + k {
		case "interface/address", "interface/dns", "peer/allowedips":
			if fields[k] != "" {
				v = fields[k] + "," + v
			}
		case "interface/privatekey", "interface/mtu", "interface/listenport", "peer/publickey", "peer/endpoint", "peer/presharedkey", "peer/persistentkeepalive":
			if fields[k] != "" {
				return no, bad
			}
		default:
			return no, errors.New("В профиле есть нестандартные параметры. Выберите обычный WireGuard без AmneziaWG, скриптов и ручных маршрутов.")
		}
		fields[k] = v
	}
	if !peer || !key(fields["privatekey"]) || !key(fields["publickey"]) {
		return no, bad
	}
	host, portText, err := net.SplitHostPort(fields["endpoint"])
	host = hostname(host)
	port, e := strconv.Atoi(portText)
	if err != nil || e != nil || port < 1 || port > 65535 || host == "" {
		return no, bad
	}
	var addresses, allowed []string
	ipv4, ipv6, all4, all6 := false, false, false, false
	for _, value := range strings.Split(fields["address"], ",") {
		value = strings.TrimSpace(value)
		if ip, er := netip.ParseAddr(value); er == nil {
			value = netip.PrefixFrom(ip, ip.BitLen()).String()
		}
		p, er := netip.ParsePrefix(value)
		if er != nil {
			return no, bad
		}
		if p.Addr().Is4() {
			ipv4 = true
		} else {
			ipv6 = true
		}
		addresses = append(addresses, p.String())
	}
	for _, value := range strings.Split(fields["allowedips"], ",") {
		p, er := netip.ParsePrefix(strings.TrimSpace(value))
		if er != nil {
			return no, bad
		}
		if p.Bits() == 0 {
			if p.Addr().Is4() {
				all4 = true
			} else {
				all6 = true
			}
		}
		allowed = append(allowed, p.Masked().String())
	}
	if !all4 || !ipv4 {
		return no, errors.New("Для полного туннеля нужен адрес IPv4 и AllowedIPs с 0.0.0.0/0.")
	}
	wgPeer := object{"address": host, "port": port, "public_key": fields["publickey"], "allowed_ips": allowed}
	if v := fields["presharedkey"]; v != "" {
		if !key(v) {
			return no, bad
		}
		wgPeer["pre_shared_key"] = v
	}
	if v := fields["persistentkeepalive"]; v != "" && v != "off" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 || n > 65535 {
			return no, bad
		}
		wgPeer["persistent_keepalive_interval"] = n
	}
	vpn := object{"tag": "vpn", "type": "wireguard", "address": addresses, "private_key": fields["privatekey"], "peers": []object{wgPeer}}
	if v := fields["mtu"]; v != "" {
		mtu, e := strconv.Atoi(v)
		if e != nil || mtu < 576 || mtu > 9000 {
			return no, fmt.Errorf("Недопустимый MTU в WireGuard.")
		}
		vpn["mtu"] = mtu
	}
	p := Profile{Kind: "WireGuard", Name: host, Server: host, vpn: vpn, v4only: !ipv6 || !all6}
	for _, val := range strings.Split(fields["dns"], ",") {
		if ip, err := netip.ParseAddr(strings.TrimSpace(val)); err == nil {
			if p.dns == "" {
				p.dns = ip.String()
			}
			if ip.Is4() {
				p.dns4 = ip.String()
				break
			}
		}
	}
	return p, nil
}
