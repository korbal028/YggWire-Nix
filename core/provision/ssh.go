package provision

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
	"yggwire/core/overlay"
	"yggwire/core/profile"
)

//go:embed installer.py
var installer string

//go:embed server_hook.py
var hook []byte

type Request struct {
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	User         string   `json:"user"`
	Password     string   `json:"password"`
	PrivateKey   string   `json:"private_key"`
	KeyPassword  string   `json:"key_password"`
	SudoPassword string   `json:"sudo_password"`
	HostKey      string   `json:"host_key"`
	Name         string   `json:"name"`
	Peers        []string `json:"peers"`
}

func (r Request) Validate() error {
	if len(r.Name) > 160 || strings.ContainsAny(r.Name, "\x00\r\n") {
		return errors.New("неверное имя профиля")
	}
	if strings.ContainsAny(r.Host, "\x00\r\n\t /@") || len(r.Host) > 253 || r.Host == "" {
		return errors.New("неверный SSH адрес")
	}
	if r.Port < 1 || r.Port > 65535 || r.User == "" || len(r.User) > 64 || strings.ContainsAny(r.User, "\x00\r\n") {
		return errors.New("неверный SSH порт или пользователь")
	}
	if len(r.PrivateKey) > 1<<20 || len(r.Password) > 4096 || len(r.KeyPassword) > 4096 || strings.ContainsAny(r.SudoPassword, "\r\n") {
		return errors.New("неверные учётные данные")
	}
	return profile.ValidatePeers(r.Peers)
}

type Progress func(string)
type Connection struct {
	mu     sync.Mutex
	r      Request
	node   *overlay.Node
	closed bool
	dialer func(context.Context) (net.Conn, error)
}

func New(r Request) (*Connection, error) {
	if e := r.Validate(); e != nil {
		return nil, e
	}
	c := &Connection{r: r}
	if ip, e := netip.ParseAddr(r.Host); e == nil && netip.MustParsePrefix("200::/7").Contains(ip) {
		node, e := overlay.NewNode(nil, r.Peers)
		if e != nil {
			return nil, e
		}
		c.node = node
	}
	return c, nil
}
func (c *Connection) dial(ctx context.Context) (net.Conn, error) {
	if c.dialer != nil {
		return c.dialer(ctx)
	}
	address := net.JoinHostPort(c.r.Host, strconv.Itoa(c.r.Port))
	if c.node == nil {
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}
	for {
		attempt, stop := context.WithTimeout(ctx, 5*time.Second)
		conn, e := c.node.Dial(attempt, "tcp", address)
		stop()
		if e == nil {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
func (c *Connection) handshake(ctx context.Context, config *ssh.ClientConfig) (*ssh.Client, error) {
	conn, e := c.dial(ctx)
	if e != nil {
		return nil, e
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn.SetDeadline(deadline)
	client, chans, requests, e := ssh.NewClientConn(conn, net.JoinHostPort(c.r.Host, strconv.Itoa(c.r.Port)), config)
	if e != nil {
		conn.Close()
		return nil, e
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(client, chans, requests), nil
}

var errProbe = errors.New("host key probe complete")

func (c *Connection) Fingerprint(ctx context.Context) (string, error) {
	var fingerprint string
	config := &ssh.ClientConfig{User: c.r.User, HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fingerprint = ssh.FingerprintSHA256(key)
		return errProbe
	}}
	client, e := c.handshake(ctx, config)
	if client != nil {
		client.Close()
	}
	if fingerprint != "" {
		return fingerprint, nil
	}
	if e != nil {
		return "", fmt.Errorf("SSH проверка сервера: %w", e)
	}
	return "", errors.New("сервер не прислал SSH ключ")
}
func (c *Connection) auth() ([]ssh.AuthMethod, error) {
	r := c.r
	if r.PrivateKey != "" {
		var signer ssh.Signer
		var e error
		if r.KeyPassword != "" {
			signer, e = ssh.ParsePrivateKeyWithPassphrase([]byte(r.PrivateKey), []byte(r.KeyPassword))
		} else {
			signer, e = ssh.ParsePrivateKey([]byte(r.PrivateKey))
		}
		if e != nil {
			return nil, errors.New("SSH приватный ключ не прочитан; проверьте формат и пароль ключа")
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	}
	if r.Password == "" {
		return nil, errors.New("нужен пароль SSH или приватный ключ")
	}
	return []ssh.AuthMethod{ssh.Password(r.Password), ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
		if len(questions) != 1 {
			return nil, errors.New("многошаговая SSH аутентификация не поддерживается")
		}
		return []string{r.Password}, nil
	})}, nil
}
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func (c *Connection) Install(ctx context.Context, approved string, progress Progress) (profile.Profile, error) {
	var p profile.Profile
	if !strings.HasPrefix(approved, "SHA256:") || len(approved) > 128 {
		return p, errors.New("подтвердите отпечаток SSH сервера")
	}
	methods, e := c.auth()
	if e != nil {
		return p, e
	}
	config := &ssh.ClientConfig{User: c.r.User, Auth: methods, HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if ssh.FingerprintSHA256(key) != approved {
			return errors.New("SSH ключ сервера изменился; установка остановлена")
		}
		return nil
	}}
	progress("SSH: подключение и аутентификация…")
	client, e := c.handshake(ctx, config)
	if e != nil {
		return p, fmt.Errorf("SSH: %w", e)
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	private, public, e := profile.NewKey()
	if e != nil {
		return p, e
	}
	psk := profile.RandomKey()
	id := profile.NewID()
	input := map[string]any{"id": id, "client_public_key": public, "preshared_key": psk, "peers": c.r.Peers, "hook": base64.StdEncoding.EncodeToString(hook)}
	data, _ := json.Marshal(input)
	bootstrap := "if ! command -v python3 >/dev/null 2>&1; then export DEBIAN_FRONTEND=noninteractive; apt-get update >&2 && apt-get install -y python3 >&2 || exit 1; fi; exec python3 -c " + quote(installer)
	command := "sh -c " + quote(bootstrap)
	stdin := string(data)
	if c.r.User != "root" {
		if c.r.SudoPassword != "" {
			command = "sudo -S -p '' " + command
			stdin = c.r.SudoPassword + "\n" + stdin
		} else {
			command = "sudo -n " + command
		}
	}
	session, e := client.NewSession()
	if e != nil {
		return p, e
	}
	defer session.Close()
	session.Stdin = strings.NewReader(stdin)
	out, e := session.StdoutPipe()
	if e != nil {
		return p, e
	}
	errout, e := session.StderrPipe()
	if e != nil {
		return p, e
	}
	if e = session.Start(command); e != nil {
		return p, e
	}
	// Only our structured progress messages are emitted. apt/gpg subprocess
	// output is captured server-side and never mixed with passwords or configs.
	var result struct {
		Server    string `json:"server_ygg"`
		Port      int    `json:"port"`
		Address   string `json:"address"`
		PublicKey string `json:"server_public_key"`
		Error     string `json:"error"`
		Stage     string `json:"stage"`
	}
	decoder := json.NewDecoder(io.LimitReader(out, 1<<20))
	var last struct {
		Server    string
		Port      int
		Address   string
		PublicKey string
	}
	var stderr bytes.Buffer
	done := make(chan struct{})
	go func() { defer close(done); io.Copy(&stderr, io.LimitReader(errout, 8192)); io.Copy(io.Discard, errout) }()
	for {
		e = decoder.Decode(&result)
		if e == io.EOF {
			break
		}
		if e != nil {
			return p, errors.New("сервер прислал неверный ответ установки")
		}
		if result.Stage != "" {
			progress(result.Stage)
		}
		if result.Error != "" {
			return p, errors.New(result.Error)
		}
		if result.Server != "" {
			last.Server, last.Port, last.Address, last.PublicKey = result.Server, result.Port, result.Address, result.PublicKey
		}
		result = struct {
			Server    string `json:"server_ygg"`
			Port      int    `json:"port"`
			Address   string `json:"address"`
			PublicKey string `json:"server_public_key"`
			Error     string `json:"error"`
			Stage     string `json:"stage"`
		}{}
	}
	wait := session.Wait()
	<-done
	if wait != nil {
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		return p, errors.New("установка по SSH не завершена; проверьте sudo/root и наличие Python 3 на сервере")
	}
	p = profile.Profile{Version: 1, ID: id, Name: c.r.Name, Server: last.Server, Port: last.Port, Address: last.Address, ServerAddress: "10.89.0.1", PrivateKey: private, ServerPublicKey: last.PublicKey, PresharedKey: psk, DNS: "1.1.1.1", MTU: 1200, Peers: c.r.Peers}
	if p.Name == "" {
		p.Name = "YggWire · " + c.r.Host
	}
	return p, p.Validate()
}
func (c *Connection) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	node := c.node
	c.mu.Unlock()
	if node != nil {
		node.Close()
	}
}
