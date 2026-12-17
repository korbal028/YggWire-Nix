package vpn

import (
	"fmt"
	"golang.org/x/sys/windows"
	"runtime"
	"syscall"
	"unsafe"
)

// Windows Filtering Platform ABI, amd64. A dynamic session removes its filters
// automatically, including if Windows terminates this process.
// https://learn.microsoft.com/windows/win32/api/fwpmtypes/ns-fwpmtypes-fwpm_filter0
// https://learn.microsoft.com/windows/win32/api/fwpmtypes/ns-fwpmtypes-fwpm_session0
// GUIDs are the public identifiers from the Windows SDK fwpmu.h.
type displayData struct{ Name, Description *uint16 }
type wfpSession struct {
	Key                       windows.GUID
	Display                   displayData
	Flags, Timeout, ProcessID uint32
	SID, Username             uintptr
	KernelMode                int32
}
type wfpValue struct {
	Type  uint32
	Value uintptr
}
type wfpBlob struct {
	Size uint32
	Data uintptr
}
type wfpCondition struct {
	Key   windows.GUID
	Match uint32
	Value wfpValue
}
type wfpAction struct {
	Type uint32
	Key  windows.GUID
}
type wfpFilter struct {
	Key             windows.GUID
	Display         displayData
	Flags           uint32
	Provider        uintptr
	Data            wfpBlob
	Layer, SubLayer windows.GUID
	Weight          wfpValue
	Count           uint32
	Conditions      *wfpCondition
	Action          wfpAction
	_               [4]byte
	Context         [16]byte
	Reserved        uintptr
	ID              uint64
	EffectiveWeight wfpValue
}

var wfp = windows.NewLazySystemDLL("fwpuclnt.dll")

func guid(s string) windows.GUID {
	g, e := windows.GUIDFromString(s)
	if e != nil {
		panic(e)
	}
	return g
}
func protectDNS(luid uint64) (func(), error) {
	name, _ := windows.UTF16PtrFromString("YggWire DNS")
	s := wfpSession{Display: displayData{Name: name}, Flags: 1}
	var handle windows.Handle
	code, _, _ := wfp.NewProc("FwpmEngineOpen0").Call(0, 10, 0, uintptr(unsafe.Pointer(&s)), uintptr(unsafe.Pointer(&handle)))
	if code != 0 {
		return nil, fmt.Errorf("WFP DNS: %w", syscall.Errno(code))
	}
	closeEngine := func() { wfp.NewProc("FwpmEngineClose0").Call(uintptr(handle)) }
	var pinned runtime.Pinner
	pinned.Pin(&luid)
	defer pinned.Unpin()
	conditions := []wfpCondition{
		{Key: guid("{c35a604d-d22b-4e1a-91b4-68f674ee674b}"), Match: 0, Value: wfpValue{Type: 2, Value: 53}},
		{Key: guid("{4cd62a49-59c3-4969-b7f3-bda5d32890a4}"), Match: 10, Value: wfpValue{Type: 4, Value: uintptr(unsafe.Pointer(&luid))}},
	}
	for _, layer := range []string{"{c38d57d1-05a7-4c33-904f-7fbceee60e82}", "{4a72393b-319f-44bc-84c3-ba54dcb3b6b4}"} {
		filter := wfpFilter{Display: displayData{Name: name}, Layer: guid(layer), Count: uint32(len(conditions)), Conditions: &conditions[0], Action: wfpAction{Type: 0x1001}}
		var id uint64
		code, _, _ := wfp.NewProc("FwpmFilterAdd0").Call(uintptr(handle), uintptr(unsafe.Pointer(&filter)), 0, uintptr(unsafe.Pointer(&id)))
		runtime.KeepAlive(luid)
		runtime.KeepAlive(conditions)
		if code != 0 {
			closeEngine()
			return nil, fmt.Errorf("фильтр DNS: %w", syscall.Errno(code))
		}
	}
	return closeEngine, nil
}
