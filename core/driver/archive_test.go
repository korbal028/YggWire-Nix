package driver

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestUnverifiedDriverNeverExtracted(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("wintun/bin/amd64/wintun.dll")
	w.Write([]byte("untrusted DLL"))
	z.Close()
	for _, input := range [][]byte{nil, []byte("broken download"), buf.Bytes()} {
		dll, _, e := Extract(input)
		if e == nil || len(dll) != 0 {
			t.Fatal("unverified DLL accepted")
		}
	}
}
