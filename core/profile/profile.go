// Package profile defines the validated data plane configuration and encrypted
// bearer links. SSH credentials never belong to this schema.
package profile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

const Version = 1
const MaxPayload = 32768
const DefaultPeer = "tcp://ygg-msk-1.averyan.ru:8363"

type Profile struct {
	Version         int      `json:"version"`
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Server          string   `json:"server_ygg"`
	Port            int      `json:"port"`
	Address         string   `json:"address"`
	ServerAddress   string   `json:"server_address"`
	PrivateKey      string   `json:"private_key"`
	ServerPublicKey string   `json:"server_public_key"`
	PresharedKey    string   `json:"preshared_key"`
	DNS             string   `json:"dns"`
	MTU             int      `json:"mtu"`
	Peers           []string `json:"peers"`
}

func (p Profile) Validate() error {
	if p.Version != Version {
		return errors.New("неподдерживаемая версия профиля")
	}
	if len(p.Name) > 160 || strings.ContainsAny(p.Name, "\x00\r\n") {
		return errors.New("неверное имя профиля")
	}
	id, e := hex.DecodeString(p.ID)
	if e != nil || len(id) != 16 {
		return errors.New("неверный идентификатор профиля")
	}
	ip, e := netip.ParseAddr(p.Server)
	if e != nil || !ip.Is6() || !netip.MustParsePrefix("200::/7").Contains(ip) || ip.Zone() != "" {
		return errors.New("нужен IPv6 сервера Yggdrasil из 200::/7")
	}
	if p.Port < 1024 || p.Port > 65535 {
		return errors.New("неверный порт WireGuard")
	}
	address, e := netip.ParsePrefix(p.Address)
	if e != nil || !address.Addr().Is4() || address.Bits() != 32 || !address.Addr().IsPrivate() {
		return errors.New("неверный IPv4 адрес клиента")
	}
	server, e := netip.ParseAddr(p.ServerAddress)
	if e != nil || !server.Is4() || !server.IsPrivate() || server == address.Addr() {
		return errors.New("неверный внутренний адрес сервера")
	}
	dns, e := netip.ParseAddr(p.DNS)
	if e != nil || !dns.Is4() || dns.IsLoopback() || dns.IsUnspecified() || dns.IsMulticast() {
		return errors.New("неверный DNS")
	}
	if p.MTU < 576 || p.MTU > 1400 {
		return errors.New("неверный MTU")
	}
	for _, key := range []string{p.PrivateKey, p.ServerPublicKey, p.PresharedKey} {
		if _, e := KeyBytes(key); e != nil {
			return e
		}
	}
	return ValidatePeers(p.Peers)
}
func ValidatePeers(peers []string) error {
	if len(peers) < 1 || len(peers) > 16 {
		return errors.New("нужно от 1 до 16 пиров Yggdrasil")
	}
	for _, peer := range peers {
		u, e := url.Parse(peer)
		if e != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(peer) > 2048 || (u.Scheme != "tcp" && u.Scheme != "tls" && u.Scheme != "quic") {
			return errors.New("неверный URI пира")
		}
		n, e := strconv.Atoi(u.Port())
		if e != nil || n < 1 || n > 65535 {
			return errors.New("неверный порт пира")
		}
	}
	return nil
}
func KeyBytes(value string) ([]byte, error) {
	b, e := base64.StdEncoding.DecodeString(value)
	if e != nil || len(b) != 32 {
		return nil, errors.New("неверный ключ WireGuard")
	}
	var zero byte
	for _, v := range b {
		zero |= v
	}
	if zero == 0 {
		return nil, errors.New("нулевой ключ WireGuard")
	}
	return b, nil
}
func NewKey() (private, public string, err error) {
	key, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		return "", "", e
	}
	return base64.StdEncoding.EncodeToString(key.Bytes()), base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}
func RandomKey() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.StdEncoding.EncodeToString(b)
}
func NewID() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func (p Profile) Endpoint() string { return net.JoinHostPort(p.Server, strconv.Itoa(p.Port)) }
func (p Profile) UAPI() (string, error) {
	if e := p.Validate(); e != nil {
		return "", e
	}
	private, _ := KeyBytes(p.PrivateKey)
	public, _ := KeyBytes(p.ServerPublicKey)
	psk, _ := KeyBytes(p.PresharedKey)
	return fmt.Sprintf("private_key=%x\nreplace_peers=true\npublic_key=%x\npreshared_key=%x\nendpoint=%s\nallowed_ip=0.0.0.0/0\npersistent_keepalive_interval=25\n", private, public, psk, p.Endpoint()), nil
}
func Seal(p Profile) (string, error) {
	if e := p.Validate(); e != nil {
		return "", e
	}
	data, e := json.Marshal(p)
	if e != nil {
		return "", e
	}
	if len(data) > MaxPayload {
		return "", errors.New("профиль слишком большой")
	}
	key := make([]byte, 32)
	if _, e = io.ReadFull(rand.Reader, key); e != nil {
		return "", e
	}
	block, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(block)
	nonce := make([]byte, g.NonceSize())
	if _, e = io.ReadFull(rand.Reader, nonce); e != nil {
		return "", e
	}
	sealed := g.Seal(nonce, nonce, data, []byte("YggWireProfile/v1"))
	return "ygg://v1/" + base64.RawURLEncoding.EncodeToString(sealed) + "#" + base64.RawURLEncoding.EncodeToString(key), nil
}
func Open(link string) (Profile, error) {
	var p Profile
	link = strings.TrimSpace(link)
	if len(link) > MaxPayload*2 || !strings.HasPrefix(link, "ygg://v1/") {
		return p, errors.New("неверная ссылка ygg://v1/")
	}
	pieces := strings.Split(strings.TrimPrefix(link, "ygg://v1/"), "#")
	if len(pieces) != 2 {
		return p, errors.New("в ссылке нет ключа расшифровки")
	}
	key, e := base64.RawURLEncoding.DecodeString(pieces[1])
	if e != nil || len(key) != 32 {
		return p, errors.New("неверный ключ ссылки")
	}
	data, e := base64.RawURLEncoding.DecodeString(pieces[0])
	if e != nil || len(data) < 28 {
		return p, errors.New("повреждённый профиль")
	}
	block, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(block)
	raw, e := g.Open(nil, data[:g.NonceSize()], data[g.NonceSize():], []byte("YggWireProfile/v1"))
	if e != nil {
		return p, errors.New("проверка подлинности профиля не пройдена")
	}
	if len(raw) > MaxPayload {
		return p, errors.New("профиль слишком большой")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(&p); e != nil {
		return p, errors.New("неверное содержимое профиля")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return p, errors.New("лишние данные профиля")
	}
	return p, p.Validate()
}
