package vpn

import (
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"sync"
	"unsafe"
)

type Device struct {
	failures                                            chan error
	dll                                                 *windows.DLL
	adapter, session                                    uintptr
	readEvent, stopEvent                                windows.Handle
	luid                                                uint64
	mu                                                  sync.RWMutex
	readers                                             sync.WaitGroup
	closed                                              bool
	once                                                sync.Once
	receive, release, allocate, send, end, closeAdapter *windows.Proc
}

func OpenDevice(path string) (*Device, error) {
	handle, e := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if e != nil {
		return nil, e
	}
	dll := &windows.DLL{Name: path, Handle: handle}
	d := &Device{dll: dll, failures: make(chan error, 1)}
	procs := make(map[string]*windows.Proc)
	for _, name := range []string{"WintunCreateAdapter", "WintunCloseAdapter", "WintunStartSession", "WintunEndSession", "WintunGetReadWaitEvent", "WintunReceivePacket", "WintunReleaseReceivePacket", "WintunAllocateSendPacket", "WintunSendPacket", "WintunGetAdapterLUID"} {
		p, e := dll.FindProc(name)
		if e != nil {
			dll.Release()
			return nil, e
		}
		procs[name] = p
	}
	d.receive = procs["WintunReceivePacket"]
	d.release = procs["WintunReleaseReceivePacket"]
	d.allocate = procs["WintunAllocateSendPacket"]
	d.send = procs["WintunSendPacket"]
	d.end = procs["WintunEndSession"]
	d.closeAdapter = procs["WintunCloseAdapter"]
	name, _ := windows.UTF16PtrFromString("YggWire")
	kind, _ := windows.UTF16PtrFromString("YggWire VPN")
	// Wintun removes this temporary adapter when its final handle is closed.
	d.adapter, _, e = procs["WintunCreateAdapter"].Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(kind)), 0)
	if d.adapter == 0 {
		dll.Release()
		return nil, fmt.Errorf("создание адаптера Wintun: %w", e)
	}
	d.session, _, e = procs["WintunStartSession"].Call(d.adapter, 4<<20)
	if d.session == 0 {
		d.closeAdapter.Call(d.adapter)
		dll.Release()
		return nil, fmt.Errorf("запуск Wintun: %w", e)
	}
	ev, _, _ := procs["WintunGetReadWaitEvent"].Call(d.session)
	d.readEvent = windows.Handle(ev)
	d.stopEvent, e = windows.CreateEvent(nil, 1, 0, nil)
	if e != nil {
		d.end.Call(d.session)
		d.closeAdapter.Call(d.adapter)
		dll.Release()
		return nil, e
	}
	procs["WintunGetAdapterLUID"].Call(d.adapter, uintptr(unsafe.Pointer(&d.luid)))
	return d, nil
}
func (d *Device) Read(b []byte) (int, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return 0, io.EOF
	}
	d.readers.Add(1)
	d.mu.Unlock()
	defer d.readers.Done()
	for {
		d.mu.RLock()
		closed := d.closed
		d.mu.RUnlock()
		if closed {
			return 0, io.EOF
		}
		var size uint32
		ptr, _, e := d.receive.Call(d.session, uintptr(unsafe.Pointer(&size)))
		if ptr != 0 {
			if int(size) > len(b) {
				d.release.Call(d.session, ptr)
				return 0, io.ErrShortBuffer
			}
			n := copy(b, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), size))
			d.release.Call(d.session, ptr)
			return n, nil
		}
		if e != windows.ERROR_NO_MORE_ITEMS {
			err := fmt.Errorf("Wintun read: %w", e)
			d.fail(err)
			return 0, err
		}
		result, e := windows.WaitForMultipleObjects([]windows.Handle{d.stopEvent, d.readEvent}, false, windows.INFINITE)
		if e != nil {
			return 0, e
		}
		if result == windows.WAIT_OBJECT_0 {
			return 0, io.EOF
		}
	}
}
func (d *Device) Write(b []byte) (int, error) {
	if len(b) < 1 || len(b) > 65535 {
		return 0, fmt.Errorf("неверный размер IP пакета")
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return 0, io.ErrClosedPipe
	}
	ptr, _, e := d.allocate.Call(d.session, uintptr(len(b)))
	// A full ring drops this packet; TCP will retransmit it. Do not stop the IP pump.
	if ptr == 0 {
		if e == windows.ERROR_BUFFER_OVERFLOW {
			return len(b), nil
		}
		err := fmt.Errorf("Wintun write: %w", e)
		d.fail(err)
		return 0, err
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(b)), b)
	d.send.Call(d.session, ptr)
	return len(b), nil
}
func (d *Device) Close() error {
	d.once.Do(func() {
		d.mu.Lock()
		d.closed = true
		d.mu.Unlock()
		windows.SetEvent(d.stopEvent)
		d.readers.Wait()
		d.mu.Lock()
		defer d.mu.Unlock()
		d.end.Call(d.session)
		d.closeAdapter.Call(d.adapter)
		windows.CloseHandle(d.stopEvent)
		d.dll.Release()
	})
	return nil
}

func (d *Device) fail(err error) {
	select {
	case d.failures <- err:
	default:
	}
}
