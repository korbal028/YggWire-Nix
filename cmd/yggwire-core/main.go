//go:build linux && !android

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	"yggwire/core/profile"
	"yggwire/core/provision"
	"yggwire/core/store"
	"yggwire/core/vpn"
)

var outputMu sync.Mutex

func send(v any) { outputMu.Lock(); defer outputMu.Unlock(); json.NewEncoder(os.Stdout).Encode(v) }
func rootVPN() error {
	reader := bufio.NewReader(os.Stdin)
	line, e := reader.ReadString('\n')
	if e != nil {
		return e
	}
	if len(line) > 131072 {
		return errors.New("профиль слишком большой")
	}
	var req struct {
		Profile profile.Profile `json:"profile"`
		Seed    string          `json:"seed"`
	}
	if e = json.Unmarshal([]byte(line), &req); e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer cancel()
	go func() { io.Copy(io.Discard, reader); cancel() }()
	e = vpn.Run(ctx, req.Profile, req.Seed, func(s vpn.Status) {
		send(map[string]any{"type": "vpn", "text": s.Text, "connected": s.Connected, "diagnostics": s.Diagnostics})
	})
	if ctx.Err() != nil {
		return nil
	}
	return e
}

type Request struct {
	ID       int               `json:"id"`
	Op       string            `json:"op"`
	Index    int               `json:"index"`
	Link     string            `json:"link"`
	Approved string            `json:"approved"`
	Server   provision.Request `json:"server"`
}

func serve() error {
	s, e := store.Load()
	if e != nil {
		return e
	}
	if e = store.Save(s); e != nil {
		return e
	}
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(make([]byte, 4096), 2<<20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	input := make(chan []byte)
	go func() {
		defer close(input)
		for scan.Scan() {
			b := append([]byte(nil), scan.Bytes()...)
			select {
			case input <- b:
			case <-ctx.Done():
				return
			}
		}
		cancel()
	}()
	for line := range input {
		var r Request
		if e = json.Unmarshal(line, &r); e != nil {
			send(map[string]any{"error": "неверная команда"})
			continue
		}
		var data any
		var err error
		switch r.Op {
		case "list":
			items := []map[string]any{}
			for _, p := range s.Profiles {
				items = append(items, map[string]any{"name": p.Name, "server": p.Server, "id": p.ID})
			}
			data = map[string]any{"profiles": items, "selected": s.Selected}
		case "import":
			var p profile.Profile
			p, err = profile.Open(r.Link)
			if err == nil {
				err = s.Add(p)
			}
			if err == nil {
				err = store.Save(s)
			}
		case "export", "vpn":
			if r.Index < 0 || r.Index >= len(s.Profiles) {
				err = errors.New("профиль не выбран")
			} else if r.Op == "export" {
				data, err = profile.Seal(s.Profiles[r.Index])
			} else {
				s.Selected = r.Index
				err = store.Save(s)
				data = map[string]any{"profile": s.Profiles[r.Index], "seed": s.Seed}
			}
		case "delete":
			if r.Index >= 0 && r.Index < len(s.Profiles) {
				s.Profiles = append(s.Profiles[:r.Index], s.Profiles[r.Index+1:]...)
				s.Selected = 0
				err = store.Save(s)
			}
		case "fingerprint", "install":
			var c *provision.Connection
			c, err = provision.New(r.Server)
			if err == nil {
				job, stop := context.WithTimeout(ctx, 20*time.Minute)
				if r.Op == "fingerprint" {
					data, err = c.Fingerprint(job)
				} else {
					var p profile.Profile
					p, err = c.Install(job, r.Approved, func(stage string) { send(map[string]any{"type": "progress", "text": stage}) })
					if err == nil {
						err = s.Add(p)
					}
					if err == nil {
						err = store.Save(s)
					}
				}
				stop()
				c.Close()
			}
		default:
			err = errors.New("неизвестная команда")
		}
		reply := map[string]any{"id": r.ID, "data": data}
		if err != nil {
			reply["error"] = err.Error()
		}
		send(reply)
	}
	return scan.Err()
}
func main() {
	var e error
	if len(os.Args) == 2 && os.Args[1] == "--vpn" {
		e = rootVPN()
	} else if len(os.Args) == 1 {
		e = serve()
	} else {
		e = errors.New("неверные аргументы")
	}
	if e != nil {
		send(map[string]any{"type": "error", "error": e.Error()})
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
