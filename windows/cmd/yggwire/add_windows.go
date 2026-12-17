package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"
	"unsafe"
	"yggwire/core/profile"
	"yggwire/core/provision"
)

var dialog, linkEdit uintptr
var fields map[string]uintptr
var serverMode, adminBusy bool

func showAdd() {
	if running || adminBusy {
		return
	}
	if dialog != 0 {
		call("SetForegroundWindow", dialog)
		return
	}
	serverMode = false
	dialog = framedWindow("YggWire.Add", "Добавить подключение", 720, 580, hwnd)
	label(dialog, "Импортируйте полную ссылку ygg://", 24, 24, 665)
	linkEdit = control(dialog, "EDIT", "", 0x00b110c4, 24, 62, 665, 300, 201)
	call("SendMessageW", linkEdit, 0xc5, 65536, 0)
	control(dialog, "BUTTON", "Импортировать", 0x10001, 24, 385, 210, 42, 1)
	control(dialog, "BUTTON", "Установка по SSH", 0x10000, 252, 385, 210, 42, 3)
	control(dialog, "BUTTON", "Экспорт ygg://", 0x10000, 480, 385, 209, 42, 4)
	label(dialog, "Полная ссылка даёт доступ к VPN.", 24, 455, 665)
	label(dialog, "Один профиль используйте на одном устройстве одновременно.", 24, 486, 665)
	enable(hwnd, false)
	call("ShowWindow", dialog, 1)
}
func serverForm() {
	call("SendMessageW", dialog, 0x10, 0, 0)
	serverMode = true
	dialog = framedWindow("YggWire.Add", "Установить Yggdrasil + WireGuard", 760, 670, hwnd)
	fields = map[string]uintptr{}
	add := func(key, caption, value string, x, y, width int, style uint32) {
		label(dialog, caption, x, y, width)
		fields[key] = control(dialog, "EDIT", value, style, x, y+26, width, 34, uintptr(210+len(fields)))
	}
	standard := uint32(0x00810080)
	add("name", "Название", "Мой VPS", 24, 16, 340, standard)
	add("host", "IP / домен / Ygg IPv6", "", 390, 16, 340, standard)
	add("user", "SSH пользователь", "root", 24, 92, 250, standard)
	add("port", "SSH порт", "22", 290, 92, 74, standard|0x2000)
	add("password", "Пароль SSH", "", 390, 92, 340, standard|0x20)
	add("key_password", "Пароль приватного ключа", "", 24, 168, 340, standard|0x20)
	add("sudo_password", "Пароль sudo (если нужен)", "", 390, 168, 340, standard|0x20)
	label(dialog, "Приватный SSH ключ: PEM или полный путь к файлу", 24, 249, 690)
	fields["private_key"] = control(dialog, "EDIT", "", 0x00b110c4, 24, 279, 706, 122, 230)
	label(dialog, "Пиры Yggdrasil — по одному в строке", 24, 417, 690)
	fields["peers"] = control(dialog, "EDIT", profile.DefaultPeer, 0x00b110c4, 24, 447, 706, 72, 231)
	label(dialog, "Debian / Ubuntu · root или sudo · данные SSH не сохраняются", 24, 533, 706)
	control(dialog, "BUTTON", "Продолжить", 0x10001, 24, 586, 340, 42, 1)
	control(dialog, "BUTTON", "Отмена", 0x10000, 390, 586, 340, 42, 2)
	enable(hwnd, false)
	call("ShowWindow", dialog, 1)
}
func addProfile(p profile.Profile) {
	old := settings
	if e := settings.Add(p); e != nil {
		alert(hwnd, e.Error())
		return
	}
	if !saveStore() {
		settings = old
		return
	}
	fillProfiles()
	record("Добавлен профиль: " + p.Name)
}
func installServer() {
	req := provision.Request{Name: textOf(fields["name"]), Host: strings.TrimSpace(textOf(fields["host"])), Port: 22, User: strings.TrimSpace(textOf(fields["user"])), Password: textOf(fields["password"]), PrivateKey: textOf(fields["private_key"]), KeyPassword: textOf(fields["key_password"]), SudoPassword: textOf(fields["sudo_password"])}
	if e := json.Unmarshal([]byte(textOf(fields["port"])), &req.Port); e != nil {
		alert(dialog, "Неверный SSH порт")
		return
	}
	for _, p := range strings.Split(textOf(fields["peers"]), "\n") {
		if p = strings.TrimSpace(p); p != "" {
			req.Peers = append(req.Peers, p)
		}
	}
	if req.PrivateKey != "" && !strings.Contains(req.PrivateKey, "-----BEGIN") {
		f, e := os.Open(strings.TrimSpace(req.PrivateKey))
		if e != nil {
			alert(dialog, e.Error())
			return
		}
		info, e := f.Stat()
		if e != nil || info.Size() > 1<<20 {
			f.Close()
			alert(dialog, "Неверный файл ключа")
			return
		}
		b := make([]byte, info.Size())
		_, e = f.Read(b)
		f.Close()
		if e != nil {
			alert(dialog, e.Error())
			return
		}
		req.PrivateKey = string(b)
	}
	if e := req.Validate(); e != nil {
		alert(dialog, e.Error())
		return
	}
	call("SendMessageW", dialog, 0x10, 0, 0)
	adminBusy = true
	status = "Проверка SSH сервера…"
	invalidate(hwnd)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Minute)
	go func() {
		c, e := provision.New(req)
		if e != nil {
			stop()
			post(func() {
				adminBusy = false
				status = "Не подключено"
				alert(hwnd, e.Error())
				invalidate(hwnd)
			})
			return
		}
		fp, e := c.Fingerprint(ctx)
		if e != nil {
			stop()
			c.Close()
			post(func() {
				adminBusy = false
				status = "Не подключено"
				alert(hwnd, e.Error())
				invalidate(hwnd)
			})
			return
		}
		post(func() {
			msg := u16(req.Host + "\n\n" + fp + "\n\nСверьте отпечаток с сервером. Доверять ключу и установить YggWire?")
			title := u16("Проверка SSH сервера")
			if call("MessageBoxW", hwnd, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(title)), 0x124) != 6 {
				stop()
				c.Close()
				adminBusy = false
				status = "Не подключено"
				invalidate(hwnd)
				return
			}
			status = "Установка на сервер…"
			invalidate(hwnd)
			go func() {
				defer stop()
				defer c.Close()
				p, e := c.Install(ctx, fp, func(t string) { post(func() { status = t; record(t); invalidate(hwnd) }) })
				post(func() {
					adminBusy = false
					status = "Не подключено"
					if e != nil {
						alert(hwnd, e.Error())
					} else {
						addProfile(p)
						status = "Сервер готов"
					}
					invalidate(hwnd)
				})
			}()
		})
	}()
}
func addProc(w uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case 0x111:
		switch wp & 0xffff {
		case 1:
			if serverMode {
				installServer()
			} else {
				p, e := profile.Open(textOf(linkEdit))
				if e != nil {
					alert(w, e.Error())
					return 0
				}
				addProfile(p)
				call("SendMessageW", w, 0x10, 0, 0)
			}
		case 2:
			call("SendMessageW", w, 0x10, 0, 0)
		case 3:
			serverForm()
		case 4:
			i := selected()
			if i < 0 || i >= len(settings.Profiles) {
				alert(w, "Сначала добавьте профиль")
				return 0
			}
			link, e := profile.Seal(settings.Profiles[i])
			if e != nil {
				alert(w, e.Error())
				return 0
			}
			setText(linkEdit, link)
			call("SetFocus", linkEdit)
			call("SendMessageW", linkEdit, 0xb1, 0, ^uintptr(0))
			call("SendMessageW", linkEdit, 0x301, 0, 0)
			alert(w, "Ссылка скопирована. Получатель полной ссылки сможет подключиться.")
		}
		return 0
	case 0x10:
		enable(hwnd, true)
		call("DestroyWindow", w)
		dialog = 0
		fields = nil
		call("SetForegroundWindow", hwnd)
		return 0
	case 0x138, 0x133:
		gc("SetTextColor", wp, white)
		gc("SetBkColor", wp, bg)
		if msg == 0x133 {
			gc("SetBkColor", wp, surface)
			return fieldBrush
		}
		return brush
	case 0x14:
		var r rect
		call("GetClientRect", w, uintptr(unsafe.Pointer(&r)))
		fill(wp, r, bg)
		return 1
	}
	return call("DefWindowProcW", w, uintptr(msg), wp, lp)
}
