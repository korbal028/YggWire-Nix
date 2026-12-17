//go:build linux && !android

package vpn

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func readDNSFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fakeResolved(t *testing.T, failCommand string) string {
	t.Helper()
	// An absolute interpreter works in both a Nix sandbox and ordinary Linux.
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!" + shell + "\n" +
		"printf '%s\\n' \"$*\" >> \"$YGGWIRE_DNS_TEST_LOG\"\n" +
		"if [ \"$1\" = \"$YGGWIRE_DNS_TEST_FAIL\" ]; then exit 1; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "resolvectl"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("YGGWIRE_DNS_TEST_LOG", log)
	t.Setenv("YGGWIRE_DNS_TEST_FAIL", failCommand)
	return log
}

func TestNixOSRequiresResolvedWithoutTouchingResolver(t *testing.T) {
	for _, available := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "stopped"}[available], func(t *testing.T) {
			if available {
				fakeResolved(t, "status")
			} else {
				t.Setenv("PATH", t.TempDir())
			}
			path := filepath.Join(t.TempDir(), "resolv.conf")
			original := "nameserver 192.0.2.1\n"
			if err := os.WriteFile(path, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			_, err := manageSystemDNS(path, true, "10.89.0.1")
			if err == nil || !strings.Contains(err.Error(), "services.yggwire.enable") {
				t.Fatalf("expected NixOS setup error, got %v", err)
			}
			if got := readDNSFile(t, path); got != original {
				t.Fatalf("resolver changed: %q", got)
			}
			if _, err := os.Lstat(filepath.Join(filepath.Dir(path), ".yggwire-resolv.conf.original")); !os.IsNotExist(err) {
				t.Fatalf("unexpected backup: %v", err)
			}
		})
	}
}

func TestResolvedRoutesAllDNSAndReverts(t *testing.T) {
	log := fakeResolved(t, "")
	restore, err := manageSystemDNS(filepath.Join(t.TempDir(), "resolv.conf"), true, "10.89.0.1")
	if err != nil {
		t.Fatal(err)
	}
	restore()
	want := "status\ndns yggwire0 10.89.0.1\ndomain yggwire0 ~.\ndefault-route yggwire0 yes\nrevert yggwire0\n"
	if got := readDNSFile(t, log); got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}
}

func TestResolvedFailureRollsBackWithoutFallback(t *testing.T) {
	for _, fail := range []string{"dns", "domain", "default-route"} {
		t.Run(fail, func(t *testing.T) {
			log := fakeResolved(t, fail)
			path := filepath.Join(t.TempDir(), "resolv.conf")
			if err := os.WriteFile(path, []byte("original\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := manageSystemDNS(path, true, "10.89.0.1"); err == nil {
				t.Fatal("expected failure")
			}
			if !strings.HasSuffix(readDNSFile(t, log), "revert yggwire0\n") {
				t.Fatal("DNS configuration was not reverted")
			}
			if readDNSFile(t, path) != "original\n" {
				t.Fatal("resolver changed after resolved failure")
			}
		})
	}
}

func TestFallbackPreservesSymlinkAndRejectsStaleBackup(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	target := filepath.Join(dir, "system-resolver")
	path := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(target, []byte("nameserver 192.0.2.1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("system-resolver", path); err != nil {
		t.Fatal(err)
	}
	restore, err := manageSystemDNS(path, false, "10.89.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readDNSFile(t, path), "nameserver 10.89.0.1\n") {
		t.Fatal("VPN resolver not installed")
	}
	if _, err := manageSystemDNS(path, false, "10.89.0.2"); err == nil {
		t.Fatal("accepted stale backup")
	}
	restore()
	if got, err := os.Readlink(path); err != nil || got != "system-resolver" {
		t.Fatalf("original symlink not restored: %q, %v", got, err)
	}
	if got := readDNSFile(t, path); got != "nameserver 192.0.2.1\n" {
		t.Fatalf("original resolver changed: %q", got)
	}
}
