//go:build linux && !android

package vpn

import "testing"

func TestWireGuardConflict(t *testing.T) {
	for _, tc := range []struct {
		name, output, want string
	}{
		{"no interfaces", `[]`, ""},
		{"filtered interfaces", `[{},{},{},{},{},{},{},{},{}]`, ""},
		{"interface", `[{"ifname":"wgyggtest","operstate":"UNKNOWN"}]`, "сначала отключите другой WireGuard: wgyggtest"},
		{"down interface among placeholders", `[{},{"ifname":"wg0","operstate":"DOWN"},{}]`, "сначала отключите другой WireGuard: wg0"},
		{"multiple interfaces", `[{"ifname":"wg0"},{},{"ifname":"wg1"}]`, "сначала отключите другой WireGuard: wg0, wg1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := wireGuardConflict([]byte(tc.output))
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestWireGuardConflictInvalidJSON(t *testing.T) {
	for _, output := range []string{``, `[{`, `{}`, `[{"ifname":42}]`} {
		if err := wireGuardConflict([]byte(output)); err == nil {
			t.Errorf("accepted invalid output %q", output)
		}
	}
}
