//go:build linux && !android

package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"yggwire/core/profile"
)

func TestEncryptedStoreAndTamper(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	private, public, e := profile.NewKey()
	if e != nil {
		t.Fatal(e)
	}
	p := profile.Profile{Version: 1, ID: profile.NewID(), Name: "test", Server: "200::1", Port: 51840, Address: "10.89.0.2/32", ServerAddress: "10.89.0.1", PrivateKey: private, ServerPublicKey: public, PresharedKey: profile.RandomKey(), DNS: "1.1.1.1", MTU: 1200, Peers: []string{profile.DefaultPeer}}
	if e = s.Add(p); e != nil {
		t.Fatal(e)
	}
	if e = Save(s); e != nil {
		t.Fatal(e)
	}
	dir, _ := Directory()
	path := filepath.Join(dir, "profiles.dat")
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(data, []byte(private)) {
		t.Fatal("plaintext private key")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("file permissions")
	}
	loaded, e := Load()
	if e != nil || len(loaded.Profiles) != 1 || loaded.Profiles[0].PrivateKey != private || loaded.Seed != s.Seed {
		t.Fatal("roundtrip", e)
	}
	data[len(data)-1] ^= 1
	os.WriteFile(path, data, 0600)
	if _, e = Load(); e == nil {
		t.Fatal("tampered store accepted")
	}
}
