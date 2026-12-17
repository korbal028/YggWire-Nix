package profile

import (
	"strings"
	"testing"
)

func example(t *testing.T) Profile {
	t.Helper()
	private, _, e := NewKey()
	if e != nil {
		t.Fatal(e)
	}
	_, public, e := NewKey()
	if e != nil {
		t.Fatal(e)
	}
	return Profile{Version: 1, ID: NewID(), Name: "VPS", Server: "200::2", Port: 51840, Address: "10.89.0.2/32", ServerAddress: "10.89.0.1", PrivateKey: private, ServerPublicKey: public, PresharedKey: RandomKey(), DNS: "1.1.1.1", MTU: 1200, Peers: []string{DefaultPeer}}
}
func TestBearerLinkRoundtripAndTampering(t *testing.T) {
	p := example(t)
	a, e := Seal(p)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Seal(p)
	if e != nil || a == b {
		t.Fatal("encryption must use fresh key and nonce")
	}
	decoded, e := Open(a)
	if e != nil || decoded.PrivateKey != p.PrivateKey || decoded.Server != p.Server {
		t.Fatal("roundtrip", e)
	}
	if strings.Contains(a, p.PrivateKey) || strings.Contains(a, "private_key") {
		t.Fatal("plaintext key in link")
	}
	raw := []byte(a)
	raw[20] = 'A'
	if string(raw) == a {
		raw[20] = 'B'
	}
	if _, e := Open(string(raw)); e == nil {
		t.Fatal("tampered link accepted")
	}
	for _, raw := range []string{"ygg://v2/foo", "ygg://v1/foo", "ygg://v1/foo#bad", strings.Repeat("a", MaxPayload*3)} {
		if _, e := Open(raw); e == nil {
			t.Fatal("invalid link accepted")
		}
	}
}
func TestEndpointAndKeysCannotInjectUAPI(t *testing.T) {
	for _, ip := range []string{"1.2.3.4", "2001:db8::1", "200::1\nallowed_ip=::/0", "200::1%eth0"} {
		p := example(t)
		p.Server = ip
		if _, e := p.UAPI(); e == nil {
			t.Fatal("bad endpoint accepted")
		}
	}
	p := example(t)
	p.PrivateKey = "bad\nlisten_port=22"
	if _, e := p.UAPI(); e == nil {
		t.Fatal("bad key accepted")
	}
}
