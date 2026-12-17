// Package driver obtains the official signed Wintun distribution.
package driver

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

const URL = "https://files.lainlife.org/wintun.zip"
const OfficialURL = "https://www.wintun.net/builds/wintun-0.14.1.zip"

// Published at https://www.wintun.net/ (Wintun 0.14.1).
const ArchiveSHA256 = "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51"
const MaxArchive = 16 << 20

func Extract(data []byte) (dll, license []byte, err error) {
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != ArchiveSHA256 {
		return nil, nil, fmt.Errorf("контрольная сумма Wintun не совпадает; файл не будет загружен")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, nil, e
	}
	for _, f := range z.File {
		if f.Name != "wintun/bin/amd64/wintun.dll" && f.Name != "wintun/LICENSE.txt" {
			continue
		}
		if f.UncompressedSize64 > 16<<20 {
			return nil, nil, fmt.Errorf("слишком большой файл Wintun")
		}
		r, e := f.Open()
		if e != nil {
			return nil, nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, 16<<20))
		r.Close()
		if e != nil {
			return nil, nil, e
		}
		if f.Name == "wintun/bin/amd64/wintun.dll" {
			dll = b
		} else {
			license = b
		}
	}
	if len(dll) == 0 || len(license) == 0 {
		return nil, nil, fmt.Errorf("в архиве нет драйвера amd64 или лицензии")
	}
	return dll, license, nil
}
