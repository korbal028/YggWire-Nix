package overlay

import (
	"context"
	"errors"
	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
	"github.com/yggdrasil-network/yggdrasil-go/src/ipv6rwc"
	"strings"
	"testing"
	"time"
)

func TestPeerDiagnosticsDistinguishesLinksAndRedactsURI(t *testing.T) {
	raw := "tls://peer.test:443?password=do-not-log"
	text := peerDiagnostics([]core.PeerInfo{{URI: raw, LastError: errors.New("failed: " + raw)}, {URI: "tcp://other.test:1234", Up: true, RXBytes: 70, TXBytes: 90}})
	if strings.Contains(text, "do-not-log") || strings.Contains(text, "?password") {
		t.Fatal("peer query secret leaked")
	}
	for _, want := range []string{"подключено 1 из 2", "tls://peer.test:443: failed:", "RX=70 TX=90"} {
		if !strings.Contains(text, want) {
			t.Fatal("missing", want, text)
		}
	}
}
func TestWaitingForPeersIsCancellableWithoutHostNetworking(t *testing.T) {
	cfg := config.GenerateConfig()
	if e := cfg.GenerateSelfSignedCertificate(); e != nil {
		t.Fatal(e)
	}
	c, e := core.New(cfg.Certificate, nil, core.NodeInfoPrivacy(true))
	if e != nil {
		t.Fatal(e)
	}
	stack, e := New(ipv6rwc.NewReadWriteCloser(c), c.Address(), false)
	if e != nil {
		c.Stop()
		t.Fatal(e)
	}
	n := &Node{Stack: stack, core: c, ip: c.Address()}
	defer n.Close()
	if up, total := n.PeerCounts(); up != 0 || total != 0 {
		t.Fatal(up, total)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if e = n.WaitPeers(ctx); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	if !strings.Contains(n.Diagnostics(), "подключено 0 из 0") {
		t.Fatal(n.Diagnostics())
	}
}
