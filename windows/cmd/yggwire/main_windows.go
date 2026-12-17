package main

import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
	"yggwire/core/profile"
	"yggwire/core/store"
	"yggwire/core/vpn"
)

const version = "0.1.0"
const uiEvent = 0x8001

var hwnd, combo uintptr
var settings store.Store
var cancel context.CancelFunc
var running, connected, closing bool
var status = "Не подключено"
var lastDiag string
var journal []string
var jobs = make(chan func(), 128)
var stateMu sync.Mutex // prevents a worker from posting after window destruction
var alive = true

func post(f func()) {
	stateMu.Lock()
	defer stateMu.Unlock()
	if !alive {
		return
	}
	select {
	case jobs <- f:
		call("PostMessageW", hwnd, uiEvent, 0, 0)
	default:
	}
}
func record(text string) {
	journal = append(journal, time.Now().Format("15:04:05")+"  "+text)
	if len(journal) > 100 {
		journal = journal[len(journal)-100:]
	}
	updateLog()
}
func selected() int { return int(int32(call("SendMessageW", combo, 0x147, 0, 0))) }
func fillProfiles() {
	call("SendMessageW", combo, 0x14b, 0, 0)
	for _, p := range settings.Profiles {
		s := u16(p.Name)
		call("SendMessageW", combo, 0x143, 0, uintptr(unsafe.Pointer(s)))
	}
	if len(settings.Profiles) > 0 {
		if settings.Selected < 0 || settings.Selected >= len(settings.Profiles) {
			settings.Selected = 0
		}
		call("SendMessageW", combo, 0x14e, uintptr(settings.Selected), 0)
	}
	invalidate(hwnd)
}
func saveStore() bool {
	if e := store.Save(settings); e != nil {
		alert(hwnd, "Не удалось сохранить настройки: "+e.Error())
		return false
	}
	return true
}
func toggle() {
	if adminBusy {
		return
	}
	if running {
		if cancel != nil {
			cancel()
		}
		status = "Отключение…"
		connected = false
		invalidate(hwnd)
		return
	}
	i := selected()
	if i < 0 || i >= len(settings.Profiles) {
		showAdd()
		return
	}
	if !saveStore() {
		return
	}
	p := settings.Profiles[i]
	seed := settings.Seed
	ctx, stop := context.WithCancel(context.Background())
	cancel = stop
	running = true
	connected = false
	status = "Подключение…"
	lastDiag = ""
	enable(combo, false)
	record(status + " " + p.Name)
	invalidate(hwnd)
	go func() {
		err := vpn.Run(ctx, p, seed, func(s vpn.Status) {
			post(func() {
				if ctx.Err() != nil {
					return
				}
				if status != s.Text {
					record(s.Text)
				}
				status = s.Text
				connected = s.Connected
				if s.Diagnostics != "" {
					lastDiag = s.Diagnostics
					updateLog()
				}
				invalidate(hwnd)
			})
		})
		wasCanceled := ctx.Err() != nil
		stop()
		post(func() {
			running = false
			connected = false
			cancel = nil
			enable(combo, true)
			if err != nil && !wasCanceled {
				status = "Не удалось подключиться"
				record(err.Error())
				lastDiag += "\n\nОшибка: " + err.Error()
			} else {
				status = "Не подключено"
				record("Соединение остановлено")
			}
			updateLog()
			invalidate(hwnd)
			if closing {
				call("DestroyWindow", hwnd)
			}
		})
	}()
}
func mainProc(w uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case uiEvent:
		for {
			select {
			case f := <-jobs:
				f()
			default:
				return 0
			}
		}
	case 0x111:
		switch wp & 0xffff {
		case 901:
			toggle()
			return 0
		case 902:
			showAdd()
			return 0
		case 903:
			showLog()
			return 0
		case 904:
			if running {
				toggle()
			}
			return 0
		}
		if wp&0xffff == 100 && wp>>16 == 1 {
			settings.Selected = selected()
			saveStore()
			invalidate(w)
		}
		return 0
	case 0x201:
		x, y := int(int16(lp&0xffff)), int(int16(lp>>16))
		fx, fy := float64(x)/scale, float64(y)/scale
		if (fx-230)*(fx-230)+(fy-280)*(fy-280) < 88*88 {
			toggle()
			return 0
		}
		if running {
			return 0
		}
		if (fx-230)*(fx-230)+(fy-455)*(fy-455) < 24*24 {
			showAdd()
			return 0
		}
		if fx > 185 && fx < 275 && fy > 552 && fy < 590 {
			removeProfile()
			return 0
		}
	case 0x202: // journal remains available during connection
		x, y := float64(int16(lp&0xffff))/scale, float64(int16(lp>>16))/scale
		if x > 115 && x < 345 && y > 601 && y < 643 {
			showLog()
			return 0
		}
	case 0x20:
		return 1
	case 0x138, 0x133:
		gc("SetTextColor", wp, white)
		gc("SetBkColor", wp, surface)
		return fieldBrush
	case 0xf:
		paintMain(w)
		return 0
	case 0x10:
		if dialog != 0 {
			call("SendMessageW", dialog, 0x10, 0, 0)
		}
		if running {
			closing = true
			status = "Отключение…"
			connected = false
			cancel()
			invalidate(w)
			return 0
		}
		call("DestroyWindow", w)
		return 0
	case 0x16: // WM_ENDSESSION: release network resources on logoff/shutdown
		if wp != 0 && cancel != nil {
			cancel()
		}
		return 0
	case 0x2b1: // WM_DPICHANGED
		scale = float64(wp&0xffff) / 96
		r := (*rect)(unsafe.Pointer(lp))
		call("SetWindowPos", w, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
		refreshFonts()
		layoutMain()
		invalidate(w)
		return 0
	case 2:
		stateMu.Lock()
		alive = false
		stateMu.Unlock()
		call("PostQuitMessage", 0)
		return 0
	}
	return call("DefWindowProcW", w, uintptr(msg), wp, lp)
}
func refreshFonts() {
	for _, f := range []uintptr{font, smallFont, titleFont, monoFont} {
		if f != 0 {
			gc("DeleteObject", f)
		}
	}
	font = makeFont(16, 400, "Segoe UI")
	smallFont = makeFont(13, 400, "Segoe UI")
	titleFont = makeFont(30, 600, "Segoe UI")
	monoFont = makeFont(13, 400, "Consolas")
	if combo != 0 {
		call("SendMessageW", combo, 0x30, font, 1)
	}
}
func layoutMain() { call("MoveWindow", combo, pos(55), pos(507), pos(350), pos(210), 1) }
func removeProfile() {
	i := selected()
	if i < 0 || i >= len(settings.Profiles) {
		return
	}
	name, title := u16("Удалить профиль «"+settings.Profiles[i].Name+"»?"), u16("YggWire")
	if call("MessageBoxW", hwnd, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), 0x24) != 6 {
		return
	}
	old := settings
	settings.Profiles = append(append([]profile.Profile{}, settings.Profiles[:i]...), settings.Profiles[i+1:]...)
	settings.Selected = 0
	if !saveStore() {
		settings = old
	}
	fillProfiles()
}
func paintMain(w uintptr) {
	var ps paintStruct
	dc := call("BeginPaint", w, uintptr(unsafe.Pointer(&ps)))
	var area rect
	call("GetClientRect", w, uintptr(unsafe.Pointer(&area)))
	mem := gc("CreateCompatibleDC", dc)
	bmp := gc("CreateCompatibleBitmap", dc, uintptr(area.Right), uintptr(area.Bottom))
	old := gc("SelectObject", mem, bmp)
	fill(mem, area, bg)
	drawText(mem, "YggWire", 0, 35, 460, 44, titleFont, white, 0x25)
	drawText(mem, "СВОБОДА СОЕДИНЕНИЯ", 0, 86, 460, 25, smallFont, muted, 0x25)
	color := muted
	if running {
		color = teal
	}
	drawText(mem, status, 25, 134, 410, 34, font, color, 0x25)
	ellipse(mem, 136, 186, 188, 188, surface)
	ellipse(mem, 146, 196, 168, 168, rgb(16, 58, 63))
	if connected {
		ellipse(mem, 146, 196, 168, 168, teal)
	}
	ink := teal
	if connected {
		ink = bg
	}
	// Native GDI power glyph: circular stroke and a vertical stem.
	p := gc("CreatePen", 0, pos(6), ink)
	op := gc("SelectObject", mem, p)
	ob := gc("SelectObject", mem, gc("GetStockObject", 5))
	gc("Arc", mem, pos(198), pos(248), pos(262), pos(312), pos(215), pos(251), pos(245), pos(251))
	gc("SelectObject", mem, op)
	gc("SelectObject", mem, ob)
	gc("DeleteObject", p)
	line(mem, 230, 239, 230, 279, 6, ink)
	hint := "Нажмите, чтобы подключиться"
	if running {
		hint = "Нажмите, чтобы отключиться"
	}
	if len(settings.Profiles) == 0 {
		hint = "Добавьте подключение через +"
	}
	drawText(mem, hint, 30, 391, 400, 29, smallFont, muted, 0x25)
	ellipse(mem, 207, 432, 46, 46, surface)
	line(mem, 219, 455, 241, 455, 2, teal)
	line(mem, 230, 444, 230, 466, 2, teal)
	drawText(mem, "Удалить", 160, 556, 140, 28, smallFont, muted, 0x25)
	if len(settings.Profiles) == 0 {
		drawText(mem, "Нет сохранённых подключений", 50, 507, 360, 32, font, muted, 0x25)
	}
	drawText(mem, "Журнал подключения", 70, 607, 320, 30, smallFont, teal, 0x25)
	gc("BitBlt", dc, 0, 0, uintptr(area.Right), uintptr(area.Bottom), mem, 0, 0, 0xcc0020)
	gc("SelectObject", mem, old)
	gc("DeleteObject", bmp)
	gc("DeleteDC", mem)
	call("EndPaint", w, uintptr(unsafe.Pointer(&ps)))
}
func main() {
	runtime.LockOSThread()
	// Also works when resource embedding was skipped in a development build.
	if !windows.GetCurrentProcessToken().IsElevated() {
		exe, e := os.Executable()
		if e != nil {
			return
		}
		if e = windows.ShellExecute(0, u16("runas"), u16(exe), nil, nil, 1); e != nil {
			alert(0, "Для виртуального адаптера нужны права администратора: "+e.Error())
		}
		return
	}
	// Prevent two elevated copies from modifying routing at once.
	name := u16("Local\\YggWire-Windows-Client")
	mutex, e := windows.CreateMutex(nil, false, name)
	if e == windows.ERROR_ALREADY_EXISTS {
		alert(0, "YggWire уже запущен.")
		return
	}
	if e != nil {
		alert(0, e.Error())
		return
	}
	defer windows.CloseHandle(mutex)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	if p := user.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3))
	}
	if p := user.NewProc("GetDpiForSystem"); p.Find() == nil {
		dpi, _, _ := p.Call()
		if dpi > 0 {
			scale = float64(dpi) / 96
		}
	}
	brush = gc("CreateSolidBrush", bg)
	fieldBrush = gc("CreateSolidBrush", surface)
	refreshFonts()
	for name, proc := range map[string]uintptr{"YggWire.Main": syscall.NewCallback(mainProc), "YggWire.Add": syscall.NewCallback(addProc), "YggWire.Log": syscall.NewCallback(logProc)} {
		if e = register(name, proc); e != nil {
			alert(0, e.Error())
			return
		}
	}
	settings, e = store.Load()
	if e != nil {
		alert(0, "Не удалось открыть профили: "+e.Error())
		return
	}
	// Fixed size, standard Windows frame and close button, no maximize action.
	style := uint32(0x00c80000 | 0x00020000 | 0x02000000)
	r := rect{0, 0, px(460), px(660)}
	adjustFrame(&r, uintptr(style))
	class, title := u16("YggWire.Main"), u16("YggWire · "+version)
	hwnd = call("CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), uintptr(style), 0x80000000, 0x80000000, uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0, 0, instance, 0)
	if hwnd == 0 {
		alert(0, fmt.Sprint(syscall.GetLastError()))
		return
	}
	combo = control(hwnd, "COMBOBOX", "", 0x00210003, 55, 507, 350, 210, 100)
	fillProfiles()
	keys := []accelerator{{Flags: 1, Key: 0x74, Command: 901}, {Flags: 9, Key: 0x4e, Command: 902}, {Flags: 9, Key: 0x4c, Command: 903}, {Flags: 1, Key: 27, Command: 904}}
	shortcuts = call("CreateAcceleratorTableW", uintptr(unsafe.Pointer(&keys[0])), uintptr(len(keys)))
	defer call("DestroyAcceleratorTable", shortcuts)
	record("YggWire " + version + " · Windows")
	call("ShowWindow", hwnd, 1)
	call("UpdateWindow", hwnd)
	pump()
}
