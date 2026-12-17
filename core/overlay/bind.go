package overlay

import (
	"errors"
	"net"
	"net/netip"
	"sync"

	"golang.zx2c4.com/wireguard/conn"
)

// Bind uses IPv6 UDP inside the Yggdrasil userspace stack. It never opens an
// OS UDP socket to the public server IP, and has no direct-network fallback.
type Bind struct {
	mu         sync.Mutex
	OpenPacket func(uint16) (net.PacketConn, error)
	packet     net.PacketConn
}

func (b *Bind) BatchSize() int       { return 1 }
func (b *Bind) SetMark(uint32) error { return nil }
func (b *Bind) ParseEndpoint(raw string) (conn.Endpoint, error) {
	ep, e := netip.ParseAddrPort(raw)
	if e != nil || ep.Port() == 0 || ep.Addr().Zone() != "" || !netip.MustParsePrefix("200::/7").Contains(ep.Addr()) {
		return nil, errors.New("WireGuard Endpoint должен быть внутри Yggdrasil")
	}
	return &conn.StdNetEndpoint{AddrPort: ep}, nil
}
func (b *Bind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.packet != nil {
		return nil, 0, conn.ErrBindAlreadyOpen
	}
	packet, e := b.OpenPacket(port)
	if e != nil {
		return nil, 0, e
	}
	b.packet = packet
	receive := func(bufs [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		n, addr, e := packet.ReadFrom(bufs[0])
		if e != nil {
			b.mu.Lock()
			closed := b.packet != packet
			b.mu.Unlock()
			if closed {
				return 0, net.ErrClosed
			}
			return 0, e
		}
		udp, ok := addr.(*net.UDPAddr)
		if !ok {
			return 0, errors.New("неверный UDP адрес")
		}
		ip, ok := netip.AddrFromSlice(udp.IP)
		if !ok {
			return 0, errors.New("неверный UDP IP")
		}
		ip = ip.Unmap()
		if !netip.MustParsePrefix("200::/7").Contains(ip) {
			sizes[0] = 0
			return 1, nil
		}
		eps[0] = &conn.StdNetEndpoint{AddrPort: netip.AddrPortFrom(ip, uint16(udp.Port))}
		sizes[0] = n
		return 1, nil
	}
	return []conn.ReceiveFunc{receive}, uint16(packet.LocalAddr().(*net.UDPAddr).Port), nil
}
func (b *Bind) Send(bufs [][]byte, endpoint conn.Endpoint) error {
	b.mu.Lock()
	packet := b.packet
	b.mu.Unlock()
	if packet == nil {
		return net.ErrClosed
	}
	ep, ok := endpoint.(*conn.StdNetEndpoint)
	if !ok {
		return conn.ErrWrongEndpointType
	}
	addr := net.UDPAddrFromAddrPort(ep.AddrPort)
	for _, buf := range bufs {
		if _, e := packet.WriteTo(buf, addr); e != nil {
			return e
		}
	}
	return nil
}
func (b *Bind) Close() error {
	b.mu.Lock()
	packet := b.packet
	b.packet = nil
	b.mu.Unlock()
	if packet != nil {
		return packet.Close()
	}
	return nil
}
