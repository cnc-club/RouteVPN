package tunnel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SSH links can contain a repository path. Only use the server and port,
// never pass the link or its contents to a shell or an SSH client.
func sshTarget(input string, port int) (string, int) {
	s := strings.TrimSpace(input)
	if strings.HasPrefix(strings.ToLower(s), "ssh://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || strings.HasSuffix(u.Host, ":") {
			return "", 0
		}
		if _, password := u.User.Password(); password {
			return "", 0
		}
		if u.Port() != "" {
			port, _ = strconv.Atoi(u.Port())
		}
		s = u.Hostname()
	} else if host, p, err := net.SplitHostPort(s); err == nil {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return "", 0
		}
		s, port = host, int(n)
	}
	if port < 1 || port > 65535 {
		return "", 0
	}
	return hostname(s), port
}

// CheckSSH is a separate, explicit action. It checks one address using the
// running routes. It never opens an SSH session, reads keys or retries direct.
func CheckSSH(parent context.Context, input string, port int, rules []string, allowIPv6 bool) string {
	host, port := sshTarget(input, port)
	if host == "" {
		return "Укажите имя сервера или IP без логина и порт от 1 до 65535."
	}
	iface := interfaceName()
	if iface == "" {
		return "Интерфейс RouteVPN недоступен. Проверка остановлена."
	}
	family := "ip4"
	if allowIPv6 {
		family = "ip"
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		ctx, cancel := context.WithTimeout(parent, 6*time.Second)
		ips, err := net.DefaultResolver.LookupNetIP(ctx, family, host)
		cancel()
		if err != nil || len(ips) == 0 {
			return "DNS не вернул адрес сервера. Проверьте домен или укажите IP. Псевдонимы из настроек SSH не используются."
		}
		addr = ips[0]
	}
	addr = addr.Unmap()
	if addr.Is6() && !allowIPv6 {
		return "Сервер указан адресом IPv6. В RouteVPN включён режим «Только IPv4»."
	}
	if addr.IsUnspecified() || addr.IsMulticast() {
		return "Укажите адрес одного сервера."
	}
	route, ok := sshRoute(host, addr, rules, via(addr) == iface)
	if !ok {
		return route
	}
	if parent.Err() != nil || interfaceName() != iface {
		return "Состояние VPN изменилось. Проверьте ещё раз."
	}
	ctx, cancel := context.WithTimeout(parent, 18*time.Second)
	defer cancel()
	endpoint := net.JoinHostPort(addr.String(), strconv.Itoa(port))
	return fmt.Sprintf("TCP %d · %s\n%s", port, route, sshGreeting(ctx, endpoint))
}

func sshRoute(host string, ip netip.Addr, rules []string, captured bool) (string, bool) {
	// SSH has no HTTP Host or TLS SNI. If the system still has a real
	// address cached, an exception by domain alone cannot match that TCP flow.
	synthetic := netip.MustParsePrefix(fake4).Contains(ip) || netip.MustParsePrefix(fake6).Contains(ip)
	if synthetic {
		if !captured || matchingDomain(host, rules) == "" {
			return "Получен устаревший служебный IP. Проверьте домен и обновите DNS.", false
		}
		return "напрямую по домену", true
	}
	if matchingIP(ip, rules) != "" {
		return "напрямую по IP", true
	}
	if ip.IsLoopback() || matchingIP(ip, privateRanges) != "" {
		return "локальная сеть", true
	}
	if !captured {
		return "Маршрут проходит вне RouteVPN. Проверка остановлена.", false
	}
	if matchingDomain(host, rules) != "" {
		return "DNS вернул обычный IP для исключения. SSH может уйти через VPN. Проверьте системный DNS и кэш или добавьте точный IP сервера.", false
	}
	return "через VPN", true
}

func sshGreeting(ctx context.Context, address string) string {
	start := time.Now()
	var dial net.Dialer
	c, err := dial.DialContext(ctx, "tcp", address)
	if err != nil {
		if timedOut(err) {
			return "Истекло время ожидания TCP. Проверьте маршрут и доступность порта."
		}
		return "Не удалось установить TCP-соединение. Проверьте порт и доступ к серверу."
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if until, ok := ctx.Deadline(); ok {
		c.SetDeadline(until)
	}
	if _, err := io.WriteString(c, "SSH-2.0-RouteVPN\r\n"); err != nil {
		return "Соединение прервалось до ответа SSH."
	}
	// Some servers send a preamble. Do not display or retain remote text.
	lines := bufio.NewScanner(io.LimitReader(c, 4096))
	for lines.Scan() {
		if strings.HasPrefix(lines.Text(), "SSH-2.0-") || strings.HasPrefix(lines.Text(), "SSH-1.99-") {
			return fmt.Sprintf("Сервер ответил по SSH за %d мс. Вход не выполнялся.", time.Since(start).Milliseconds())
		}
	}
	if timedOut(lines.Err()) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "TCP подключён, но приветствие SSH не пришло вовремя. Проверьте порт и доступ с выбранного маршрута."
	}
	return "Соединение закрылось без приветствия SSH. Уточните порт и ограничения сервера."
}

func timedOut(err error) bool {
	var n net.Error
	return errors.As(err, &n) && n.Timeout()
}
