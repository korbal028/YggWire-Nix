package main

import (
	"strings"
	"unsafe"
)

var logWindow, logEdit uintptr

func showLog() {
	if logWindow != 0 {
		call("SetForegroundWindow", logWindow)
		return
	}
	logWindow = framedWindow("YggWire.Log", "Журнал подключения", 760, 500, hwnd)
	logEdit = control(logWindow, "EDIT", "", 0x00b108c4, 18, 18, 724, 408, 301)
	call("SendMessageW", logEdit, 0x30, monoFont, 1)
	control(logWindow, "BUTTON", "Скопировать", 0x00010000, 18, 445, 200, 36, 1)
	control(logWindow, "BUTTON", "Закрыть", 0x00010000, 542, 445, 200, 36, 2)
	updateLog()
	call("ShowWindow", logWindow, 1)
}
func updateLog() {
	if logEdit == 0 {
		return
	}
	text := strings.Join(journal, "\n")
	if lastDiag != "" {
		text += "\n\nДиагностика VPN:\n" + lastDiag
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	setText(logEdit, text)
}
func logProc(w uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case 0x111:
		switch wp & 0xffff {
		case 1:
			call("SendMessageW", logEdit, 0xb1, 0, ^uintptr(0))
			call("SendMessageW", logEdit, 0x301, 0, 0)
			call("SendMessageW", logEdit, 0xb1, ^uintptr(0), ^uintptr(0))
		case 2:
			call("SendMessageW", w, 0x10, 0, 0)
		}
		return 0
	case 0x10:
		call("DestroyWindow", w)
		logWindow = 0
		logEdit = 0
		return 0
	case 0x138, 0x133:
		gc("SetTextColor", wp, white)
		gc("SetBkColor", wp, surface)
		return fieldBrush
	case 0x14:
		var r rect
		call("GetClientRect", w, uintptr(unsafe.Pointer(&r)))
		fill(wp, r, bg)
		return 1
	}
	return call("DefWindowProcW", w, uintptr(msg), wp, lp)
}

func framedWindow(class, title string, width, height int, parent uintptr) uintptr {
	style := uintptr(0x00c80000 | 0x02000000)
	r := rect{0, 0, px(width), px(height)}
	adjustFrame(&r, style)
	var owner rect
	call("GetWindowRect", parent, uintptr(unsafe.Pointer(&owner)))
	x, y := owner.Left+px(15), owner.Top+px(40)
	var work rect
	if call("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(&work)), 0) != 0 {
		if x+r.Right-r.Left > work.Right {
			x = work.Right - (r.Right - r.Left)
		}
		if y+r.Bottom-r.Top > work.Bottom {
			y = work.Bottom - (r.Bottom - r.Top)
		}
		if x < work.Left {
			x = work.Left
		}
		if y < work.Top {
			y = work.Top
		}
	}
	return call("CreateWindowExW", 0, uintptr(unsafe.Pointer(u16(class))), uintptr(unsafe.Pointer(u16(title))), style, uintptr(x), uintptr(y), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), parent, 0, instance, 0)
}
func label(w uintptr, text string, x, y, width int) {
	control(w, "STATIC", text, 0, x, y, width, 28, 0)
}
