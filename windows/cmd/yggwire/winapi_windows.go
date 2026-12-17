package main

import (
	"golang.org/x/sys/windows"
	"runtime"
	"syscall"
	"unsafe"
)

var user = windows.NewLazySystemDLL("user32.dll")
var gdi = windows.NewLazySystemDLL("gdi32.dll")
var kernel = windows.NewLazySystemDLL("kernel32.dll")

func u16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

//go:uintptrescapes
func call(name string, args ...uintptr) uintptr {
	r, _, _ := user.NewProc(name).Call(args...)
	return r
}

//go:uintptrescapes
func gc(name string, args ...uintptr) uintptr { r, _, _ := gdi.NewProc(name).Call(args...); return r }

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type message struct {
	Window  uintptr
	ID      uint32
	W, L    uintptr
	Time    uint32
	P       point
	Private uint32
}
type paintStruct struct {
	DC              uintptr
	Erase           int32
	R               rect
	Restore, Update int32
	Reserved        [32]byte
}
type windowClass struct {
	Size, Style                   uint32
	Proc                          uintptr
	ClassExtra, WindowExtra       int32
	Instance, Icon, Cursor, Brush uintptr
	Menu, Name                    *uint16
	SmallIcon                     uintptr
}

type accelerator struct {
	Flags        uint8
	_            uint8
	Key, Command uint16
}

var shortcuts uintptr

func adjustFrame(r *rect, style uintptr) {
	p := user.NewProc("AdjustWindowRectExForDpi")
	if p.Find() == nil {
		p.Call(uintptr(unsafe.Pointer(r)), style, 0, 0, uintptr(96*scale))
		return
	}
	call("AdjustWindowRectEx", uintptr(unsafe.Pointer(r)), style, 0, 0)
}

var instance uintptr
var scale = 1.0

func px(n int) int32           { return int32(float64(n)*scale + 0.5) }
func pos(n int) uintptr        { return uintptr(px(n)) }
func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

var bg = rgb(11, 24, 31)
var surface = rgb(20, 43, 50)
var teal = rgb(39, 210, 190)
var muted = rgb(139, 172, 180)
var white = rgb(236, 249, 250)
var brush, fieldBrush uintptr
var font, smallFont, titleFont, monoFont uintptr

func makeFont(size, weight int, family string) uintptr {
	name := u16(family)
	// Negative height specifies character height, in DPI-scaled logical pixels.
	return gc("CreateFontW", uintptr(int64(-px(size))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(name)))
}
func register(name string, proc uintptr) error {
	c := windowClass{Style: 3, Proc: proc, Instance: instance, Cursor: call("LoadCursorW", 0, 32512), Name: u16(name), Icon: call("LoadIconW", instance, 101)}
	c.Size = uint32(unsafe.Sizeof(c))
	c.SmallIcon = c.Icon
	if call("RegisterClassExW", uintptr(unsafe.Pointer(&c))) == 0 {
		return syscall.GetLastError()
	}
	return nil
}
func create(class, title string, style uint32, x, y, w, h int, parent, id uintptr) uintptr {
	cn, tn := u16(class), u16(title)
	return call("CreateWindowExW", 0, uintptr(unsafe.Pointer(cn)), uintptr(unsafe.Pointer(tn)), uintptr(style), pos(x), pos(y), pos(w), pos(h), parent, id, instance, 0)
}
func control(parent uintptr, class, title string, style uint32, x, y, w, h int, id uintptr) uintptr {
	wnd := create(class, title, style|0x50000000, x, y, w, h, parent, id)
	call("SendMessageW", wnd, 0x30, font, 1)
	return wnd
}
func setText(hwnd uintptr, text string) {
	s := u16(text)
	call("SetWindowTextW", hwnd, uintptr(unsafe.Pointer(s)))
	runtime.KeepAlive(s)
}
func textOf(hwnd uintptr) string {
	n := call("GetWindowTextLengthW", hwnd)
	if n > 32768 {
		n = 32768
	}
	b := make([]uint16, n+1)
	call("GetWindowTextW", hwnd, uintptr(unsafe.Pointer(&b[0])), n+1)
	return windows.UTF16ToString(b)
}
func enable(hwnd uintptr, v bool) {
	b := uintptr(0)
	if v {
		b = 1
	}
	call("EnableWindow", hwnd, b)
}
func invalidate(hwnd uintptr) { call("InvalidateRect", hwnd, 0, 0) }
func alert(parent uintptr, text string) {
	a, b := u16(text), u16("YggWire")
	call("MessageBoxW", parent, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 0x10)
}
func drawText(dc uintptr, text string, x, y, w, h int, f uintptr, color uintptr, flags uintptr) {
	gc("SelectObject", dc, f)
	gc("SetTextColor", dc, color)
	gc("SetBkMode", dc, 1)
	r := rect{px(x), px(y), px(x + w), px(y + h)}
	t := u16(text)
	call("DrawTextW", dc, uintptr(unsafe.Pointer(t)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
}
func fill(dc uintptr, r rect, color uintptr) {
	b := gc("CreateSolidBrush", color)
	call("FillRect", dc, uintptr(unsafe.Pointer(&r)), b)
	gc("DeleteObject", b)
}
func ellipse(dc uintptr, x, y, w, h int, color uintptr) {
	b := gc("CreateSolidBrush", color)
	old := gc("SelectObject", dc, b)
	pen := gc("SelectObject", dc, gc("GetStockObject", 8))
	gc("Ellipse", dc, pos(x), pos(y), pos(x+w), pos(y+h))
	gc("SelectObject", dc, pen)
	gc("SelectObject", dc, old)
	gc("DeleteObject", b)
}
func line(dc uintptr, x, y, x2, y2, width int, color uintptr) {
	p := gc("CreatePen", 0, pos(width), color)
	old := gc("SelectObject", dc, p)
	gc("MoveToEx", dc, pos(x), pos(y), 0)
	gc("LineTo", dc, pos(x2), pos(y2))
	gc("SelectObject", dc, old)
	gc("DeleteObject", p)
}
func pump() {
	var m message
	for {
		r := int32(call("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0))
		if r <= 0 {
			return
		}
		if dialog == 0 && shortcuts != 0 && call("TranslateAcceleratorW", hwnd, shortcuts, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		if dialog != 0 && call("IsDialogMessageW", dialog, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		call("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		call("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}
