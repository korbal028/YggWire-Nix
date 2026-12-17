package vpn

import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"net"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
	"yggwire/core/profile"
)

var iphlp = windows.NewLazySystemDLL("iphlpapi.dll")

//go:uintptrescapes
func api(name string, args ...uintptr) error {
	code, _, _ := iphlp.NewProc(name).Call(args...)
	if code != 0 {
		return fmt.Errorf("%s: %w", name, syscall.Errno(code))
	}
	return nil
}
func socketIP(ip net.IP) windows.RawSockaddrInet {
	var s windows.RawSockaddrInet
	if v4 := ip.To4(); v4 != nil {
		p := (*windows.RawSockaddrInet4)(unsafe.Pointer(&s))
		p.Family = windows.AF_INET
		copy(p.Addr[:], v4)
	} else {
		p := (*windows.RawSockaddrInet6)(unsafe.Pointer(&s))
		p.Family = windows.AF_INET6
		copy(p.Addr[:], ip.To16())
	}
	return s
}
func initializeRoute() windows.MibIpForwardRow2 {
	var r windows.MibIpForwardRow2
	iphlp.NewProc("InitializeIpForwardEntry").Call(uintptr(unsafe.Pointer(&r)))
	// InitializeIpForwardEntry sets these flags TRUE and SitePrefixLength,
	// Metric and Protocol to invalid sentinels. Override all of them.
	r.Loopback = 0
	r.AutoconfigureAddress = 0
	r.Publish = 0
	r.Immortal = 0
	r.SitePrefixLength = 0
	r.Metric = 0
	r.Protocol = windows.MIB_IPPROTO_NETMGMT
	return r
}

type bypass struct {
	row   windows.MibIpForwardRow2
	owned bool
}

// Resolve and snapshot underlay routes before installing any VPN routes. Pin
// numeric endpoints so reconnects never need a DNS lookup through our own VPN.
func preparePeers(ctx context.Context, p profile.Profile) ([]string, []bypass, error) {
	var peers []string
	var routes []bypass
	seen := map[string]bool{}
	for _, raw := range p.Peers {
		u, _ := url.Parse(raw)
		host := u.Hostname()
		addresses, e := net.DefaultResolver.LookupIPAddr(ctx, host)
		if e != nil {
			continue
		}
		for _, addr := range addresses {
			ip := addr.IP
			if ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || addr.Zone != "" {
				continue
			}
			_, overlay, _ := net.ParseCIDR("200::/7")
			if overlay.Contains(ip) {
				continue
			}
			dest := socketIP(ip)
			var best windows.MibIpForwardRow2
			var source windows.RawSockaddrInet
			if e = api("GetBestRoute2", 0, 0, 0, uintptr(unsafe.Pointer(&dest)), 0, uintptr(unsafe.Pointer(&best)), uintptr(unsafe.Pointer(&source))); e != nil {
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
			if len(peers) >= 16 {
				break
			}
			peers = append(peers, uri.String())
			if seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			r := initializeRoute()
			r.InterfaceLuid = best.InterfaceLuid
			r.InterfaceIndex = best.InterfaceIndex
			r.NextHop = best.NextHop
			r.DestinationPrefix.Prefix = dest
			if ip.To4() != nil {
				r.DestinationPrefix.PrefixLength = 32
			} else {
				r.DestinationPrefix.PrefixLength = 128
			}
			r.Metric = 0
			r.Protocol = windows.MIB_IPPROTO_NETMGMT
			// Leases make bypass routes expire shortly after an abnormal process exit.
			r.ValidLifetime = 30
			r.PreferredLifetime = 30
			routes = append(routes, bypass{row: r})
		}
	}
	if len(peers) == 0 {
		return nil, nil, fmt.Errorf("не удалось найти доступный адрес пиров; проверьте интернет и список пиров")
	}
	return peers, routes, nil
}
func refreshBypasses(routes []bypass) error {
	for i := range routes {
		r := &routes[i]
		e := api("CreateIpForwardEntry2", uintptr(unsafe.Pointer(&r.row)))
		if e == nil {
			r.owned = true
			continue
		}
		if !errorCode(e, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			return e
		}
		if r.owned {
			if e = api("SetIpForwardEntry2", uintptr(unsafe.Pointer(&r.row))); e != nil {
				return e
			}
		}
	}
	return nil
}
func removeBypasses(routes []bypass) {
	for i := range routes {
		if routes[i].owned {
			api("DeleteIpForwardEntry2", uintptr(unsafe.Pointer(&routes[i].row)))
		}
	}
}
func configureDevice(ctx context.Context, d *Device, p profile.Profile) error {
	for _, addr := range []string{strings.Split(p.Address, "/")[0], "fdfe:7967:6700::1"} {
		var r windows.MibUnicastIpAddressRow
		iphlp.NewProc("InitializeUnicastIpAddressEntry").Call(uintptr(unsafe.Pointer(&r)))
		ip := net.ParseIP(addr)
		r.Address = *(*windows.RawSockaddrInet6)(unsafe.Pointer(ptrSocket(ip)))
		r.InterfaceLuid = d.luid
		r.PrefixOrigin = 1
		r.SuffixOrigin = 1
		r.OnLinkPrefixLength = 32
		if ip.To4() == nil {
			r.OnLinkPrefixLength = 128
		}
		r.DadState = 4 // IpDadStatePreferred; no duplicate address probing on a TUN.
		if e := api("CreateUnicastIpAddressEntry", uintptr(unsafe.Pointer(&r))); e != nil {
			return e
		}
	}
	for _, family := range []uint16{windows.AF_INET, windows.AF_INET6} {
		r := windows.MibIpInterfaceRow{Family: family, InterfaceLuid: d.luid}
		if e := windows.GetIpInterfaceEntry(&r); e != nil {
			return e
		}
		r.NlMtu = uint32(p.MTU)
		if family == windows.AF_INET6 && r.NlMtu < 1280 {
			r.NlMtu = 1280
		}
		r.UseAutomaticMetric = 0
		r.Metric = 1
		r.DadTransmits = 0
		r.SitePrefixLength = 0
		if e := api("SetIpInterfaceEntry", uintptr(unsafe.Pointer(&r))); e != nil {
			return e
		}
	}
	var index uint32
	if e := api("ConvertInterfaceLuidToIndex", uintptr(unsafe.Pointer(&d.luid)), uintptr(unsafe.Pointer(&index))); e != nil {
		return e
	}
	systemDir, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	for _, args := range [][]string{
		{"interface", "ipv4", "set", "dnsservers", "name=" + strconv.FormatUint(uint64(index), 10), "source=static", "address=" + p.DNS, "validate=no"},
	} {
		cmd := exec.CommandContext(ctx, filepath.Join(systemDir, "netsh.exe"), args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, e := cmd.CombinedOutput(); e != nil {
			return fmt.Errorf("настройка DNS: %w (%s)", e, out)
		}
	}
	return nil
}
func ptrSocket(ip net.IP) *windows.RawSockaddrInet { s := socketIP(ip); return &s }
func installVPNRoutes(d *Device) ([]windows.MibIpForwardRow2, error) {
	var added []windows.MibIpForwardRow2
	for _, cidr := range []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"} {
		ip, n, _ := net.ParseCIDR(cidr)
		bits, _ := n.Mask.Size()
		r := initializeRoute()
		r.InterfaceLuid = d.luid
		r.Protocol = windows.MIB_IPPROTO_NETMGMT
		r.Metric = 0
		r.DestinationPrefix = windows.IpAddressPrefix{Prefix: socketIP(ip), PrefixLength: uint8(bits)}
		r.NextHop.Family = r.DestinationPrefix.Prefix.Family
		if e := api("CreateIpForwardEntry2", uintptr(unsafe.Pointer(&r))); e != nil {
			removeVPNRoutes(added)
			return nil, e
		}
		added = append(added, r)
	}
	return added, nil
}
func removeVPNRoutes(routes []windows.MibIpForwardRow2) {
	for i := range routes {
		api("DeleteIpForwardEntry2", uintptr(unsafe.Pointer(&routes[i])))
	}
}
func flushDNS() {
	windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache").Call()
}

// Keep syscall.Errno available to errors.Is through formatted API context.
func errorCode(e error, want syscall.Errno) bool {
	for e != nil {
		if e == want {
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}
