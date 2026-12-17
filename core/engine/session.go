package engine

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"golang.zx2c4.com/wireguard/device"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
	"yggwire/core/overlay"
	"yggwire/core/profile"
	"yggwire/core/rawtun"
)

type Session struct {
	mu      sync.Mutex
	Profile profile.Profile
	node    *overlay.Node
	wg      *device.Device
	closed  bool
	events  []string
	ctx     context.Context
	cancel  context.CancelFunc
}

func New(p profile.Profile, seedHex string) (*Session, error) {
	if e := p.Validate(); e != nil {
		return nil, e
	}
	seed, e := hex.DecodeString(seedHex)
	if e != nil || len(seed) != 32 {
		return nil, errors.New("неверная идентичность узла")
	}
	node, e := overlay.NewNode(seed, p.Peers)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{Profile: p, node: node, ctx: ctx, cancel: cancel}, nil
}
func (s *Session) Address() string { return s.node.Address() }
func (s *Session) Start(rw io.ReadWriteCloser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.wg != nil {
		rw.Close()
		return errors.New("сеанс остановлен или уже запущен")
	}
	logger := &device.Logger{Verbosef: func(string, ...any) {}, Errorf: func(format string, args ...any) { s.note(fmt.Sprintf(format, args...)) }}
	wg := device.NewDevice(rawtun.New(rw, s.Profile.MTU), &overlay.Bind{OpenPacket: s.node.ListenUDP}, logger)
	config, e := s.Profile.UAPI()
	if e == nil {
		e = wg.IpcSet(config)
	}
	if e == nil {
		e = wg.Up()
	}
	if e != nil {
		wg.Close()
		return e
	}
	s.wg = wg
	return nil
}
func (s *Session) note(text string) {
	// WireGuard can emit from its worker goroutines during Start/Close.
	// Separate event lock avoids re-entering the session lifecycle mutex.
	eventMu.Lock()
	defer eventMu.Unlock()
	s.events = append(s.events, text)
	if len(s.events) > 16 {
		s.events = s.events[len(s.events)-16:]
	}
}

var eventMu sync.Mutex

func (s *Session) Stats() map[string]int64 {
	s.mu.Lock()
	wg := s.wg
	s.mu.Unlock()
	stats := map[string]int64{}
	if wg == nil {
		return stats
	}
	raw, e := wg.IpcGet()
	if e != nil {
		return stats
	}
	// IpcGet also includes private_key and preshared_key. Export only counters.
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "last_handshake_time_sec", "tx_bytes", "rx_bytes":
			n, _ := strconv.ParseInt(v, 10, 64)
			stats[k] = n
		}
	}
	return stats
}

// WaitPeers is used before establishing Android's VPN interface so an
// unreachable underlay is reported before WireGuard setup is attempted.
func (s *Session) WaitPeers() error {
	ctx, cancel := context.WithTimeout(s.ctx, 60*time.Second)
	defer cancel()
	if e := s.node.WaitPeers(ctx); e != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return errors.New("Yggdrasil: нет соединений с пирами. Проверьте интернет или измените пиры выбранного подключения; подробности в журнале")
	}
	return nil
}
func (s *Session) Probe() error {
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	defer cancel()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if s.Stats()["last_handshake_time_sec"] > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			if s.ctx.Err() != nil {
				return s.ctx.Err()
			}
			up, total := s.node.PeerCounts()
			if up == 0 {
				return fmt.Errorf("Yggdrasil: подключённых пиров нет (0/%d); WireGuard не получил ответа. Проверьте ошибки пиров в журнале", total)
			}
			return fmt.Errorf("WireGuard не установил handshake: %w. Пиров Yggdrasil: %d/%d; нет ответа от %s. Проверьте VPS, его Ygg-адрес, порт и ключи профиля", ctx.Err(), up, total, s.Profile.Endpoint())
		case <-tick.C:
		}
	}
}
func (s *Session) Diagnostics() string {
	stats := s.Stats()
	eventMu.Lock()
	events := strings.Join(s.events, "\n")
	eventMu.Unlock()
	return fmt.Sprintf("Ygg IP: %s\nWireGuard handshake=%d; sent=%d received=%d\n%s\n%s", s.Address(), stats["last_handshake_time_sec"], stats["tx_bytes"], stats["rx_bytes"], s.node.Diagnostics(), events)
}
func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.cancel()
	wg := s.wg
	s.wg = nil
	s.mu.Unlock()
	if wg != nil {
		wg.Close()
	}
	s.node.Close()
}
