// Package rawtun adapts an OS-provided packet device to wireguard-go's batched
// interface. TUN creation and route management belong to the platform helper.
package rawtun

import (
	"golang.zx2c4.com/wireguard/tun"
	"io"
	"os"
	"sync"
)

type Device struct {
	rw     io.ReadWriteCloser
	mtu    int
	events chan tun.Event
	once   sync.Once
}

func New(rw io.ReadWriteCloser, mtu int) *Device {
	d := &Device{rw: rw, mtu: mtu, events: make(chan tun.Event, 1)}
	d.events <- tun.EventUp
	return d
}
func (d *Device) File() *os.File           { return nil }
func (d *Device) Name() (string, error)    { return "yggwire", nil }
func (d *Device) MTU() (int, error)        { return d.mtu, nil }
func (d *Device) Events() <-chan tun.Event { return d.events }
func (d *Device) BatchSize() int           { return 1 }
func (d *Device) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	n, e := d.rw.Read(bufs[0][offset:])
	if e != nil {
		return 0, e
	}
	sizes[0] = n
	return 1, nil
}
func (d *Device) Write(bufs [][]byte, offset int) (int, error) {
	for i, b := range bufs {
		n, e := d.rw.Write(b[offset:])
		if e != nil {
			return i, e
		}
		if n != len(b)-offset {
			return i, io.ErrShortWrite
		}
	}
	return len(bufs), nil
}
func (d *Device) Close() error {
	var e error
	d.once.Do(func() { e = d.rw.Close(); close(d.events) })
	return e
}
