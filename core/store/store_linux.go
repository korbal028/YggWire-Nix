//go:build linux && !android

package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func Directory() (string, error) {
	base, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	p := filepath.Join(base, "YggWire")
	e = os.MkdirAll(p, 0700)
	return p, e
}
func localCipher() (cipher.AEAD, string, error) {
	dir, e := Directory()
	if e != nil {
		return nil, "", e
	}
	p := filepath.Join(dir, "local.key")
	b, e := os.ReadFile(p)
	if os.IsNotExist(e) {
		b = make([]byte, 32)
		if _, e = io.ReadFull(rand.Reader, b); e != nil {
			return nil, "", e
		}
		var f *os.File
		f, e = os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			_, e = f.Write(b)
			f.Close()
		} else if os.IsExist(e) {
			b, e = os.ReadFile(p)
		}
	}
	if e != nil {
		return nil, "", e
	}
	if len(b) != 32 {
		return nil, "", errors.New("повреждён локальный ключ")
	}
	block, e := aes.NewCipher(b)
	if e != nil {
		return nil, "", e
	}
	a, e := cipher.NewGCM(block)
	return a, dir, e
}
func Load() (Store, error) {
	a, dir, e := localCipher()
	if e != nil {
		return Store{}, e
	}
	b, e := os.ReadFile(filepath.Join(dir, "profiles.dat"))
	if os.IsNotExist(e) {
		return Fresh(), nil
	}
	if e != nil {
		return Store{}, e
	}
	if len(b) < a.NonceSize()+a.Overhead() || len(b) > 4<<20 {
		return Store{}, errors.New("повреждён файл профилей")
	}
	b, e = a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], []byte("YggWireStore/v1"))
	if e != nil {
		return Store{}, e
	}
	var s Store
	e = json.Unmarshal(b, &s)
	if e == nil {
		e = s.Validate()
	}
	return s, e
}
func Save(s Store) error {
	if e := s.Validate(); e != nil {
		return e
	}
	a, dir, e := localCipher()
	if e != nil {
		return e
	}
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	n := make([]byte, a.NonceSize())
	if _, e = io.ReadFull(rand.Reader, n); e != nil {
		return e
	}
	b = a.Seal(n, n, b, []byte("YggWireStore/v1"))
	f, e := os.CreateTemp(dir, "profiles-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(dir, "profiles.dat"))
}
