package engine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
	"github.com/yggdrasil-network/yggdrasil-go/src/ipv6rwc"
	"golang.zx2c4.com/wireguard/device"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"io"
	"net"
	"sync"
	"testing"
	"time"
	"yggwire/core/overlay"
	"yggwire/core/profile"
	"yggwire/core/rawtun"
)

type link struct {
	in, out chan []byte
	done    chan struct{}
	once    *sync.Once
}

func pair() (*link, *link) {
	a, b := make(chan []byte, 512), make(chan []byte, 512)
	done := make(chan struct{})
	once := &sync.Once{}
	return &link{a, b, done, once}, &link{b, a, done, once}
}
func (l *link) Read(b []byte) (int, error) {
	select {
	case data := <-l.in:
		return copy(b, data), nil
	case <-l.done:
		return 0, net.ErrClosed
	}
}
func (l *link) Write(b []byte) (int, error) {
	select {
	case l.out <- append([]byte(nil), b...):
		return len(b), nil
	case <-l.done:
		return 0, net.ErrClosed
	}
}
func (l *link) Close() error { l.once.Do(func() { close(l.done) }); return nil }
func udpOpen(s *overlay.Stack, ip string) func(uint16) (net.PacketConn, error) {
	return func(port uint16) (net.PacketConn, error) {
		return gonet.DialUDP(s.Stack, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(net.ParseIP(ip).To16()), Port: port}, nil, ipv6.ProtocolNumber)
	}
}
func wgKey(t *testing.T) (string, string) {
	t.Helper()
	a, b, e := profile.NewKey()
	if e != nil {
		t.Fatal(e)
	}
	return a, b
}
func hexkey(k string) string { b, _ := profile.KeyBytes(k); return hex.EncodeToString(b) }
func TestTCPAndUDPThroughWireGuardOverOverlayUDP(t *testing.T) {
	// Real Yggdrasil routing/encryption over an in-memory peer link: no
	// public peers, OS TUN, DNS or host sockets are required by this test.
	cc, sc := config.GenerateConfig(), config.GenerateConfig()
	if e := cc.GenerateSelfSignedCertificate(); e != nil {
		t.Fatal(e)
	}
	if e := sc.GenerateSelfSignedCertificate(); e != nil {
		t.Fatal(e)
	}
	yc, e := core.New(cc.Certificate, nil, core.NodeInfoPrivacy(true))
	if e != nil {
		t.Fatal(e)
	}
	ys, e := core.New(sc.Certificate, nil, core.NodeInfoPrivacy(true))
	if e != nil {
		yc.Stop()
		t.Fatal(e)
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go yc.HandleConn(ed25519.PrivateKey(sc.PrivateKey).Public().(ed25519.PublicKey), a, 0)
	go ys.HandleConn(ed25519.PrivateKey(cc.PrivateKey).Public().(ed25519.PublicKey), b, 0)
	outerClient, e := overlay.New(ipv6rwc.NewReadWriteCloser(yc), yc.Address(), false)
	if e != nil {
		t.Fatal(e)
	}
	defer outerClient.Close()
	outerServer, e := overlay.New(ipv6rwc.NewReadWriteCloser(ys), ys.Address(), false)
	if e != nil {
		t.Fatal(e)
	}
	defer outerServer.Close()
	ca, cb := pair()
	sa, sb := pair()
	clientHost, e := overlay.New(ca, net.ParseIP("10.89.0.2"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer clientHost.Close()
	serverHost, e := overlay.New(sa, net.ParseIP("10.89.0.1"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer serverHost.Close()
	cPriv, cPub := wgKey(t)
	sPriv, sPub := wgKey(t)
	psk := profile.RandomKey()
	logger := &device.Logger{Verbosef: func(string, ...any) {}, Errorf: func(f string, v ...any) { t.Logf(f, v...) }}
	server := device.NewDevice(rawtun.New(sb, 1200), &overlay.Bind{OpenPacket: udpOpen(outerServer, ys.Address().String())}, logger)
	defer server.Close()
	if e = server.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=51840\npublic_key=%s\npreshared_key=%s\nallowed_ip=10.89.0.2/32\n", hexkey(sPriv), hexkey(cPub), hexkey(psk))); e != nil {
		t.Fatal(e)
	}
	if e = server.Up(); e != nil {
		t.Fatal(e)
	}
	p := profile.Profile{Version: 1, ID: profile.NewID(), Name: "test", Server: ys.Address().String(), Port: 51840, Address: "10.89.0.2/32", ServerAddress: "10.89.0.1", PrivateKey: cPriv, ServerPublicKey: sPub, PresharedKey: psk, DNS: "1.1.1.1", MTU: 1200, Peers: []string{profile.DefaultPeer}}
	client := device.NewDevice(rawtun.New(cb, 1200), &overlay.Bind{OpenPacket: udpOpen(outerClient, yc.Address().String())}, logger)
	defer client.Close()
	config, e := p.UAPI()
	if e != nil {
		t.Fatal(e)
	}
	if e = client.IpcSet(config); e != nil {
		t.Fatal(e)
	}
	if e = client.Up(); e != nil {
		t.Fatal(e)
	}
	local := tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(net.ParseIP("10.89.0.1").To4()), Port: 9000}
	listener, err := gonet.ListenTCP(serverHost.Stack, local, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		c, e := listener.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		io.Copy(c, c)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tcpConn, e := gonet.DialContextTCP(ctx, clientHost.Stack, local, ipv4.ProtocolNumber)
	if e != nil {
		t.Fatal(e)
	}
	defer tcpConn.Close()
	tcpConn.SetDeadline(time.Now().Add(8 * time.Second))
	body := bytes.Repeat([]byte("WG encrypted TCP response\n"), 2048)
	if _, e = tcpConn.Write(body); e != nil {
		t.Fatal(e)
	}
	answer := make([]byte, len(body))
	if _, e = io.ReadFull(tcpConn, answer); e != nil || !bytes.Equal(body, answer) {
		t.Fatal("TCP payload", e)
	}
	local.Port = 9001
	udpServer, e := gonet.DialUDP(serverHost.Stack, &local, nil, ipv4.ProtocolNumber)
	if e != nil {
		t.Fatal(e)
	}
	defer udpServer.Close()
	go func() {
		b := make([]byte, 2048)
		n, addr, e := udpServer.ReadFrom(b)
		if e == nil {
			udpServer.WriteTo(b[:n], addr)
		}
	}()
	udpClient, e := gonet.DialUDP(clientHost.Stack, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(net.ParseIP("10.89.0.2").To4())}, &local, ipv4.ProtocolNumber)
	if e != nil {
		t.Fatal(e)
	}
	defer udpClient.Close()
	udpClient.SetDeadline(time.Now().Add(8 * time.Second))
	datagram := bytes.Repeat([]byte("voice"), 120)
	if _, e = udpClient.Write(datagram); e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 2048)
	n, e := udpClient.Read(buf)
	if e != nil || !bytes.Equal(buf[:n], datagram) {
		t.Fatal("UDP payload", e)
	}
	stats, e := client.IpcGet()
	if e != nil || !bytes.Contains([]byte(stats), []byte("last_handshake_time_sec=")) {
		t.Fatal("handshake", e)
	}
}
