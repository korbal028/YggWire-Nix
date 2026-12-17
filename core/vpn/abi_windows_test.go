package vpn

import (
	"golang.org/x/sys/windows"
	"net"
	"testing"
	"unsafe"
)

func TestWindowsAMD64ABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("AMD64 only")
	}
	var filter wfpFilter
	for _, tc := range []struct {
		name      string
		got, want uintptr
	}{
		{"FWPM_FILTER0", unsafe.Sizeof(filter), 200},
		{"FWPM_SESSION0", unsafe.Sizeof(wfpSession{}), 72},
		{"FWP_VALUE0", unsafe.Sizeof(wfpValue{}), 16},
		{"FWPM_FILTER_CONDITION0", unsafe.Sizeof(wfpCondition{}), 40},
		{"filter.action", unsafe.Offsetof(filter.Action), 128},
		{"filter.rawContext", unsafe.Offsetof(filter.Context), 152},
		{"MIB_IPFORWARD_ROW2", unsafe.Sizeof(windows.MibIpForwardRow2{}), 104},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: size/offset %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}
func TestSockaddrUnion(t *testing.T) {
	a := socketIP(net.ParseIP("192.0.2.1"))
	v4 := (*windows.RawSockaddrInet4)(unsafe.Pointer(&a))
	if v4.Family != windows.AF_INET || v4.Addr != [4]byte{192, 0, 2, 1} {
		t.Fatal("IPv4 sockaddr")
	}
	a = socketIP(net.ParseIP("2001:db8::1"))
	v6 := (*windows.RawSockaddrInet6)(unsafe.Pointer(&a))
	if v6.Family != windows.AF_INET6 || v6.Addr[15] != 1 || v6.Addr[0] != 0x20 {
		t.Fatal("IPv6 sockaddr")
	}
}

// ABI offsets are compile-time assertions as well: cross compilation verifies
// these even when the build host cannot execute a Windows test binary.
var _ [200 - unsafe.Sizeof(wfpFilter{})]byte
var _ [unsafe.Sizeof(wfpFilter{}) - 200]byte
var _ [72 - unsafe.Sizeof(wfpSession{})]byte
var _ [unsafe.Sizeof(wfpSession{}) - 72]byte
var _ [40 - unsafe.Sizeof(wfpCondition{})]byte
var _ [unsafe.Sizeof(wfpCondition{}) - 40]byte
var _ [104 - unsafe.Sizeof(windows.MibIpForwardRow2{})]byte
var _ [unsafe.Sizeof(windows.MibIpForwardRow2{}) - 104]byte
