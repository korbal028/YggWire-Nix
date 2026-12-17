// Package packetstack connects raw IP packets to a userspace TCP/IP stack.
package overlay

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

type Stack struct {
	Stack     *stack.Stack
	Link      *channel.Endpoint
	ctx       context.Context
	cancel    context.CancelFunc
	once      sync.Once
	rw        io.ReadWriteCloser
	received  atomic.Uint64
	sent      atomic.Uint64
	errorsMu  sync.Mutex
	lastError string
}

func New(rw io.ReadWriteCloser, localIP net.IP, forward bool) (*Stack, error) {
	ctx, cancel := context.WithCancel(context.Background())
	s := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4, icmp.NewProtocol6}})
	mtu := uint32(65535)
	if forward {
		mtu = 1200
	}
	link := channel.New(512, mtu, "")
	result := &Stack{Stack: s, Link: link, ctx: ctx, cancel: cancel, rw: rw}
	if err := s.CreateNIC(1, link); err != nil {
		result.Close()
		return nil, fmt.Errorf("CreateNIC: %s", err)
	}
	if localIP != nil {
		family, address := ipv6.ProtocolNumber, localIP.To16()
		if v4 := localIP.To4(); v4 != nil {
			family, address = ipv4.ProtocolNumber, v4
		}
		addr := tcpip.ProtocolAddress{Protocol: family, AddressWithPrefix: tcpip.AddrFromSlice(address).WithPrefix()}
		if err := s.AddProtocolAddress(1, addr, stack.AddressProperties{}); err != nil {
			result.Close()
			return nil, fmt.Errorf("AddProtocolAddress: %s", err)
		}
	}
	if forward {
		s.SetPromiscuousMode(1, true)
		s.SetSpoofing(1, true)
	}
	s.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}, {Destination: header.IPv6EmptySubnet, NIC: 1}})
	go result.readPackets()
	go result.writePackets()
	return result, nil
}
func (s *Stack) readPackets() {
	b := make([]byte, 65535)
	for {
		n, err := s.rw.Read(b)
		if err != nil {
			s.rememberError("read", err)
			return
		}
		if n < 1 {
			continue
		}
		s.received.Add(1)
		var p tcpip.NetworkProtocolNumber
		switch b[0] >> 4 {
		case 4:
			p = ipv4.ProtocolNumber
		case 6:
			p = ipv6.ProtocolNumber
		default:
			continue
		}
		packet := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), b[:n]...))})
		s.Link.InjectInbound(p, packet)
		packet.DecRef()
	}
}
func (s *Stack) writePackets() {
	for {
		p := s.Link.ReadContext(s.ctx)
		if p == nil {
			return
		}
		v := p.ToView()
		data := v.AsSlice()
		n, err := s.rw.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		if err == nil {
			s.sent.Add(1)
		}
		v.Release()
		p.DecRef()
		if err != nil {
			s.rememberError("write", err)
			return
		}
	}
}
func (s *Stack) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := net.LookupPort("tcp", portText)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, fmt.Errorf("only numeric overlay IP allowed")
	}
	return gonet.DialContextTCP(ctx, s.Stack, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(ip.To16()), Port: uint16(port)}, ipv6.ProtocolNumber)
}
func (s *Stack) Close() {
	s.once.Do(func() { s.cancel(); s.rw.Close(); s.Stack.Close(); s.Link.Close() })
}

func (s *Stack) rememberError(operation string, err error) {
	if s.ctx.Err() != nil {
		return
	}
	s.errorsMu.Lock()
	s.lastError = operation + ": " + err.Error()
	s.errorsMu.Unlock()
}
func (s *Stack) Diagnostics() string {
	s.errorsMu.Lock()
	message := s.lastError
	s.errorsMu.Unlock()
	return fmt.Sprintf("packets in=%d out=%d; error=%s", s.received.Load(), s.sent.Load(), message)
}
