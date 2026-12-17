package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"unsafe"
)

func Directory() (string, error) {
	path, e := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if e != nil {
		return "", e
	}
	path = filepath.Join(path, "YggWire")
	return path, os.MkdirAll(path, 0700)
}
func Load() (Store, error) {
	dir, e := Directory()
	if e != nil {
		return Store{}, e
	}
	data, e := os.ReadFile(filepath.Join(dir, "profiles.dat"))
	if os.IsNotExist(e) {
		b := make([]byte, 32)
		if _, e = rand.Read(b); e != nil {
			return Store{}, e
		}
		return Store{Seed: hex.EncodeToString(b)}, nil
	}
	if e != nil {
		return Store{}, e
	}
	if len(data) == 0 || len(data) > 2<<20 {
		return Store{}, fmt.Errorf("повреждён файл профилей")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if e = windows.CryptUnprotectData(&in, nil, nil, 0, nil, 1, &out); e != nil {
		return Store{}, fmt.Errorf("не удалось расшифровать профили Windows: %w", e)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	var s Store
	if e = json.Unmarshal(unsafe.Slice(out.Data, out.Size), &s); e != nil {
		return s, e
	}
	return s, s.Validate()
}
func Save(s Store) error {
	if e := s.Validate(); e != nil {
		return e
	}
	dir, e := Directory()
	if e != nil {
		return e
	}
	data, e := json.Marshal(s)
	if e != nil {
		return e
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if e = windows.CryptProtectData(&in, nil, nil, 0, nil, 1, &out); e != nil {
		return e
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	path := filepath.Join(dir, "profiles.dat")
	tmp, e := os.CreateTemp(dir, "profiles-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(unsafe.Slice(out.Data, out.Size))
	if e == nil {
		e = tmp.Sync()
	}
	ce := tmp.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	from, _ := windows.UTF16PtrFromString(tmp.Name())
	to, _ := windows.UTF16PtrFromString(path)
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
