package provision

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"yggwire/core/profile"
)

// A queue makes a net.Pipe writer behave like a buffered TCP socket. SSH sends
// its protocol banner before reading the other end's banner.
type queuedConn struct {
	net.Conn
	q    chan []byte
	done chan struct{}
	once sync.Once
}

func queued(c net.Conn) *queuedConn {
	b := &queuedConn{Conn: c, q: make(chan []byte, 64), done: make(chan struct{})}
	go func() {
		for {
			select {
			case p := <-b.q:
				if _, e := c.Write(p); e != nil {
					return
				}
			case <-b.done:
				return
			}
		}
	}()
	return b
}
func (c *queuedConn) Write(p []byte) (int, error) {
	select {
	case c.q <- append([]byte(nil), p...):
		return len(p), nil
	case <-c.done:
		return 0, net.ErrClosed
	}
}
func (c *queuedConn) Close() error {
	var e error
	c.once.Do(func() { close(c.done); e = c.Conn.Close() })
	return e
}
func fakeSSH(t *testing.T) (*Connection, string, *atomic.Int32) {
	t.Helper()
	_, private, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	signer, e := ssh.NewSignerFromKey(private)
	if e != nil {
		t.Fatal(e)
	}
	auth := &atomic.Int32{}
	server := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) { auth.Add(1); return nil, nil }}
	server.AddHostKey(signer)
	c, e := New(Request{Host: "127.0.0.1", Port: 22, User: "root", Password: "never-before-host-key", Peers: []string{profile.DefaultPeer}})
	if e != nil {
		t.Fatal(e)
	}
	c.dialer = func(ctx context.Context) (net.Conn, error) {
		a, b := net.Pipe()
		t.Cleanup(func() { a.Close(); b.Close() })
		go func() {
			conn, _, _, e := ssh.NewServerConn(b, server)
			if e == nil {
				conn.Close()
			}
		}()
		return queued(a), nil
	}
	t.Cleanup(c.Close)
	return c, ssh.FingerprintSHA256(signer.PublicKey()), auth
}
func TestFingerprintDoesNotSendCredentials(t *testing.T) {
	c, want, auth := fakeSSH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, e := c.Fingerprint(ctx)
	if e != nil || got != want {
		t.Fatal(got, e)
	}
	if auth.Load() != 0 {
		t.Fatal("credentials sent while probing host key")
	}
}
func TestChangedHostKeyStopsBeforePassword(t *testing.T) {
	c, _, auth := fakeSSH(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, e := c.Install(ctx, "SHA256:wrong", func(string) {})
	if e == nil || !strings.Contains(e.Error(), "ключ сервера изменился") {
		t.Fatal(e)
	}
	if auth.Load() != 0 {
		t.Fatal("password sent to unapproved host")
	}
}
