package overlay

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
	"github.com/yggdrasil-network/yggdrasil-go/src/ipv6rwc"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"yggwire/core/profile"
)

type Node struct {
	*Stack
	core *core.Core
	ip   net.IP
}

func NewNode(seed []byte, peers []string) (*Node, error) {
	if e := profile.ValidatePeers(peers); e != nil {
		return nil, e
	}
	if len(seed) == 0 {
		seed = make([]byte, 32)
		if _, e := rand.Read(seed); e != nil {
			return nil, e
		}
	}
	if len(seed) != 32 {
		return nil, net.InvalidAddrError("неверный ключ узла Yggdrasil")
	}
	c := config.GenerateConfig()
	c.PrivateKey = config.KeyBytes(ed25519.NewKeyFromSeed(seed))
	if e := c.GenerateSelfSignedCertificate(); e != nil {
		return nil, e
	}
	opts := []core.SetupOption{core.NodeInfoPrivacy(true)}
	for _, peer := range peers {
		opts = append(opts, core.Peer{URI: peer})
	}
	node, e := core.New(c.Certificate, nil, opts...)
	if e != nil {
		return nil, e
	}
	rw := ipv6rwc.NewReadWriteCloser(node)
	rw.SetMTU(65535)
	stack, e := New(rw, node.Address(), false)
	if e != nil {
		node.Stop()
		return nil, e
	}
	return &Node{Stack: stack, core: node, ip: node.Address()}, nil
}
func (n *Node) Address() string { return n.ip.String() }
func (n *Node) ListenUDP(port uint16) (net.PacketConn, error) {
	return gonet.DialUDP(n.Stack.Stack, &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(n.ip.To16()), Port: port}, nil, ipv6.ProtocolNumber)
}

// PeerCounts describes real peering links, not the locally generated Ygg IP.
func (n *Node) PeerCounts() (up, total int) {
	peers := n.core.GetPeers()
	for _, p := range peers {
		if p.Up {
			up++
		}
	}
	return up, len(peers)
}
func peerLabel(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme == "" || u.Host == "" {
		return "пир"
	}
	return u.Scheme + "://" + u.Host
}
func peerDiagnostics(peers []core.PeerInfo) string {
	up := 0
	lines := []string{}
	for _, p := range peers {
		name := peerLabel(p.URI)
		if p.Up {
			up++
			lines = append(lines, fmt.Sprintf("%s: подключён; RX=%d TX=%d", name, p.RXBytes, p.TXBytes))
			continue
		}
		message := "соединение не установлено"
		if p.LastError != nil {
			message = strings.ReplaceAll(p.LastError.Error(), p.URI, name)
			if len(message) > 600 {
				message = message[:600]
			}
		}
		lines = append(lines, name+": "+message)
	}
	return fmt.Sprintf("Пиры Yggdrasil: подключено %d из %d\n%s", up, len(peers), strings.Join(lines, "\n"))
}
func (n *Node) Diagnostics() string {
	return n.Stack.Diagnostics() + "\n" + peerDiagnostics(n.core.GetPeers())
}
func (n *Node) WaitPeers(ctx context.Context) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if up, _ := n.PeerCounts(); up > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
