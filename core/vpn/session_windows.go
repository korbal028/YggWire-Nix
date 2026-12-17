package vpn

import (
	"context"
	"fmt"
	"sync"
	"time"
	"yggwire/core/driver"
	"yggwire/core/engine"
	"yggwire/core/profile"
	"yggwire/core/store"
)

type Status struct {
	Text        string
	Connected   bool
	Diagnostics string
}

func Run(ctx context.Context, p profile.Profile, seed string, notify func(Status)) (result error) {
	if e := p.Validate(); e != nil {
		return e
	}
	update := func(t string) { notify(Status{Text: t}) }
	dir, e := store.Directory()
	if e != nil {
		return e
	}
	path, e := driver.Ensure(ctx, dir, update)
	if e != nil {
		return e
	}
	defer flushDNS()
	peers, bypasses, e := preparePeers(ctx, p)
	if e != nil {
		return e
	}
	if e = refreshBypasses(bypasses); e != nil {
		removeBypasses(bypasses)
		return e
	}
	defer removeBypasses(bypasses)
	refreshCtx, stopRefresh := context.WithCancel(ctx)
	var refreshWG sync.WaitGroup
	refreshErr := make(chan error, 1)
	refreshWG.Add(1)
	go func() {
		defer refreshWG.Done()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-refreshCtx.Done():
				return
			case <-t.C:
				if e := refreshBypasses(bypasses); e != nil {
					refreshErr <- e
					return
				}
			}
		}
	}()
	defer func() { stopRefresh(); refreshWG.Wait() }()
	p.Peers = peers
	update("Подключение к Yggdrasil…")
	s, e := engine.New(p, seed)
	if e != nil {
		return e
	}
	defer s.Close()
	defer func() {
		if result != nil && ctx.Err() == nil {
			result = fmt.Errorf("%w\n%s", result, s.Diagnostics())
		}
	}()
	stop := context.AfterFunc(ctx, s.Close)
	defer stop()
	d, e := OpenDevice(path)
	if e != nil {
		return e
	}
	defer d.Close()
	if e = configureDevice(ctx, d, p); e != nil {
		return e
	}
	if e = s.Start(d); e != nil {
		return e
	}
	update("Проверка WireGuard…")
	if e = s.Probe(); e != nil {
		return e
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	closeDNS, e := protectDNS(d.luid)
	if e != nil {
		return e
	}
	defer closeDNS()
	routes, e := installVPNRoutes(d)
	if e != nil {
		return e
	}
	defer removeVPNRoutes(routes)
	flushDNS()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		notify(Status{Text: "Подключено", Connected: true, Diagnostics: s.Diagnostics()})
		select {
		case <-ctx.Done():
			return nil
		case e := <-d.failures:
			return e
		case e := <-refreshErr:
			return e
		case <-tick.C:
		}
	}
}
