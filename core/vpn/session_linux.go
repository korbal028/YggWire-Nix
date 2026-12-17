//go:build linux && !android

package vpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"time"
	"unsafe"
	"yggwire/core/engine"
	"yggwire/core/profile"
)

const iface = "yggwire0"
const table = "51840"

type Status struct {
	Text        string
	Connected   bool
	Diagnostics string
}

func command(args ...string) error {
	c := exec.Command(args[0], args[1:]...)
	out, e := c.CombinedOutput()
	if e != nil {
		return fmt.Errorf("%s: %s: %w", args[0], strings.TrimSpace(string(out)), e)
	}
	return nil
}
func dedicatedGroup() (int, error) {
	g, e := user.LookupGroup("yggwire")
	if e != nil {
		if e = command("groupadd", "--system", "yggwire"); e != nil {
			return 0, e
		}
		g, e = user.LookupGroup("yggwire")
	}
	if e != nil {
		return 0, e
	}
	n, e := strconv.Atoi(g.Gid)
	if e != nil || n == 0 {
		return 0, errors.New("нужна отдельная системная группа yggwire")
	}
	return n, nil
}
func createTUN() (*os.File, error) {
	fd, e := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	var req struct {
		Name  [16]byte
		Flags uint16
		Pad   [22]byte
	}
	copy(req.Name[:], iface)
	req.Flags = unix.IFF_TUN | unix.IFF_NO_PI
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TUNSETIFF, uintptr(unsafe.Pointer(&req)))
	if errno != 0 {
		unix.Close(fd)
		return nil, errno
	}
	return os.NewFile(uintptr(fd), iface), nil
}
func wireGuardConflict(out []byte) error {
	var links []struct {
		Name string `json:"ifname"`
	}
	if e := json.Unmarshal(out, &links); e != nil {
		return e
	}
	var names []string
	for _, link := range links {
		// iproute2 can emit empty objects for links excluded by the type filter.
		if link.Name != "" {
			names = append(names, link.Name)
		}
	}
	if len(names) > 0 {
		return fmt.Errorf("сначала отключите другой WireGuard: %s", strings.Join(names, ", "))
	}
	return nil
}
func preflight() error {
	// NixOS declares the group in its system configuration. groupadd is only
	// needed by dedicatedGroup when the group does not already exist.
	for _, tool := range []string{"ip", "nft", "sysctl"} {
		if _, e := exec.LookPath(tool); e != nil {
			return fmt.Errorf("установите %s", tool)
		}
	}
	if _, e := resolverTool(isNixOS()); e != nil {
		return e
	}
	if _, e := net.InterfaceByName(iface); e == nil {
		return errors.New("yggwire0 уже существует")
	}
	if exec.Command("nft", "list", "table", "inet", "yggwire_client").Run() == nil {
		return errors.New("осталась таблица yggwire_client; завершите предыдущий сеанс")
	}
	out, e := exec.Command("ip", "-j", "link", "show", "type", "wireguard").Output()
	if e != nil {
		return e
	}
	if e = wireGuardConflict(out); e != nil {
		return e
	}
	out, e = exec.Command("ip", "-j", "-N", "-4", "route", "show", "table", "all").Output()
	if e != nil {
		return e
	}
	var routes []map[string]any
	if e = json.Unmarshal(out, &routes); e != nil {
		return e
	}
	for _, r := range routes {
		if fmt.Sprint(r["table"]) == table {
			return errors.New("таблица 51840 уже используется")
		}
	}
	out, e = exec.Command("ip", "-j", "-4", "rule", "show").Output()
	if e != nil {
		return e
	}
	var rules []map[string]any
	if e = json.Unmarshal(out, &rules); e != nil {
		return e
	}
	for _, r := range rules {
		if p := fmt.Sprint(r["priority"]); p == "28000" || p == "28010" {
			return errors.New("приоритеты маршрутов 28000/28010 заняты")
		}
	}
	return nil
}
func rules(gid int) string {
	return fmt.Sprintf(`table inet yggwire_client {
 chain output_mark { type route hook output priority mangle; policy accept;
  meta skgid %d meta mark set 51840 ct mark set 51840
 }
 chain restore_mark { type filter hook prerouting priority mangle; policy accept;
  ct mark 51840 meta mark set ct mark
 }
 chain ipv6_guard { type filter hook output priority -10; policy accept;
  meta nfproto ipv6 meta skgid %d accept
  meta nfproto ipv6 ip6 daddr { ::1, fe80::/10, ff00::/8, 200::/7 } accept
  meta nfproto ipv6 reject
 }
 chain tun_input { type filter hook input priority -10; policy accept;
  iifname "yggwire0" ct state established,related accept
  iifname "yggwire0" drop
 }
}
`, gid, gid)
}
func Run(ctx context.Context, p profile.Profile, seed string, notify func(Status)) error {
	if os.Geteuid() != 0 {
		return errors.New("для TUN нужны права администратора")
	}
	if e := p.Validate(); e != nil {
		return e
	}
	lock, e := os.OpenFile("/run/yggwire-client.lock", os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		return errors.New("YggWire уже подключается")
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	if e = preflight(); e != nil {
		return e
	}
	gid, e := dedicatedGroup()
	if e != nil {
		return e
	}
	if e = unix.Setgid(gid); e != nil {
		return e
	}
	d, e := createTUN()
	if e != nil {
		return e
	}
	defer d.Close()
	for _, args := range [][]string{{"ip", "addr", "add", p.Address, "dev", iface}, {"ip", "link", "set", "dev", iface, "mtu", strconv.Itoa(p.MTU), "up"}} {
		if e = command(args...); e != nil {
			return e
		}
	}
	// Pin public peering addresses before DNS is moved inside the tunnel.
	p.Peers, e = pinPeers(ctx, p.Peers)
	if e != nil {
		return e
	}
	notify(Status{Text: "Подключение к Yggdrasil…"})
	s, e := engine.New(p, seed)
	if e != nil {
		return e
	}
	defer s.Close()
	stop := context.AfterFunc(ctx, s.Close)
	defer stop()
	if e = s.Start(d); e != nil {
		return e
	}
	notify(Status{Text: "Проверка WireGuard…", Diagnostics: s.Diagnostics()})
	if e = s.Probe(); e != nil {
		return e
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	// Like wg-quick, retain src_valid_mark=1 so strict rp_filter accepts
	// replies to marked underlay sockets after full-tunnel policy routing.
	if e = command("sysctl", "-w", "net.ipv4.conf.all.src_valid_mark=1"); e != nil {
		return e
	}
	nft := exec.Command("nft", "-f", "-")
	nft.Stdin = strings.NewReader(rules(gid))
	if out, e := nft.CombinedOutput(); e != nil {
		return fmt.Errorf("nft: %s: %w", out, e)
	}
	defer command("nft", "delete", "table", "inet", "yggwire_client")
	if e = command("ip", "-4", "route", "add", "default", "dev", iface, "table", table); e != nil {
		return e
	}
	defer command("ip", "-4", "route", "flush", "table", table)
	if e = command("ip", "-4", "rule", "add", "priority", "28000", "table", "main", "suppress_prefixlength", "0"); e != nil {
		return e
	}
	defer command("ip", "-4", "rule", "del", "priority", "28000")
	if e = command("ip", "-4", "rule", "add", "priority", "28010", "not", "fwmark", table, "table", table); e != nil {
		return e
	}
	defer command("ip", "-4", "rule", "del", "priority", "28010")
	restore, e := manageDNS(p.DNS)
	if e != nil {
		return e
	}
	defer restore()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		notify(Status{Text: "Подключено", Connected: true, Diagnostics: s.Diagnostics()})
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

func pinPeers(ctx context.Context, peers []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var result []string
	for _, raw := range peers {
		u, _ := url.Parse(raw)
		host := u.Hostname()
		addresses, e := net.DefaultResolver.LookupIPAddr(ctx, host)
		if e != nil {
			continue
		}
		for _, address := range addresses {
			ip := address.IP
			if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() || address.Zone != "" {
				continue
			}
			_, ygg, _ := net.ParseCIDR("200::/7")
			if ygg.Contains(ip) {
				continue
			}
			uri := *u
			uri.Host = net.JoinHostPort(ip.String(), u.Port())
			if u.Scheme == "tls" && net.ParseIP(host) == nil {
				q := uri.Query()
				if q.Get("sni") == "" {
					q.Set("sni", host)
				}
				uri.RawQuery = q.Encode()
			}
			result = append(result, uri.String())
			if len(result) == 16 {
				return result, nil
			}
		}
	}
	if len(result) == 0 {
		return nil, errors.New("не удалось разрешить адреса пиров; проверьте интернет")
	}
	return result, nil
}
