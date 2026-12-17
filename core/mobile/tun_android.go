package mobile

import (
	"golang.org/x/sys/unix"
	"os"
)

func (s *Session) StartTun(fd int) error {
	n, e := unix.Dup(fd)
	if e != nil {
		return e
	}
	unix.CloseOnExec(n)
	if e = unix.SetNonblock(n, true); e != nil {
		unix.Close(n)
		return e
	}
	return s.s.Start(os.NewFile(uintptr(n), "yggwire-vpn"))
}
