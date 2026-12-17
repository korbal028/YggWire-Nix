// Package mobile exposes the same encrypted profiles, SSH installer and packet
// engine to Android. The Android VpnService owns VPN consent and routes.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
	"yggwire/core/engine"
	"yggwire/core/profile"
	"yggwire/core/provision"
)

func DecodeLink(link string) (string, error) {
	p, e := profile.Open(link)
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(p)
	return string(b), e
}
func EncodeProfile(raw string) (string, error) {
	var p profile.Profile
	if e := json.Unmarshal([]byte(raw), &p); e != nil {
		return "", e
	}
	return profile.Seal(p)
}

type Session struct{ s *engine.Session }

func NewSession(raw, seed string) (*Session, error) {
	var p profile.Profile
	if e := json.Unmarshal([]byte(raw), &p); e != nil {
		return nil, e
	}
	s, e := engine.New(p, seed)
	if e != nil {
		return nil, e
	}
	return &Session{s}, nil
}
func (s *Session) WaitPeers() error    { return s.s.WaitPeers() }
func (s *Session) Address() string     { return s.s.Address() }
func (s *Session) Probe() error        { return s.s.Probe() }
func (s *Session) Diagnostics() string { return s.s.Diagnostics() }
func (s *Session) Close()              { s.s.Close() }

// No OS file descriptor entry points are exposed on unsupported platforms.
type Admin struct {
	c      *provision.Connection
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	stage  string
}

func NewAdmin(raw string) (*Admin, error) {
	var r provision.Request
	if e := json.Unmarshal([]byte(raw), &r); e != nil {
		return nil, e
	}
	c, e := provision.New(r)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	return &Admin{c: c, ctx: ctx, cancel: cancel}, nil
}
func (a *Admin) Fingerprint() (string, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 100*time.Second)
	defer cancel()
	return a.c.Fingerprint(ctx)
}
func (a *Admin) Install(approved string) (string, error) {
	p, e := a.c.Install(a.ctx, approved, func(t string) { a.mu.Lock(); a.stage = t; a.mu.Unlock() })
	if e != nil {
		return "", e
	}
	if p.ID == "" {
		return "", errors.New("пустой профиль")
	}
	b, e := json.Marshal(p)
	return string(b), e
}
func (a *Admin) Status() string { a.mu.Lock(); defer a.mu.Unlock(); return a.stage }
func (a *Admin) Close()         { a.cancel(); a.c.Close() }
