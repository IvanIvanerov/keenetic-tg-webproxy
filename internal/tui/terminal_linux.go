//go:build linux

package tui

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"
	"unsafe"
)

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

type terminal struct {
	inFd   int
	outFd  int
	saved  syscall.Termios
	once   sync.Once
	active bool
}

func ioctl(fd int, request uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func isTerminal(fd int) bool {
	var termios syscall.Termios
	return ioctl(fd, syscall.TCGETS, unsafe.Pointer(&termios)) == nil
}

func terminalSize(fd int) (int, int, error) {
	var ws winsize
	if err := ioctl(fd, syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0, err
	}
	if ws.Col == 0 || ws.Row == 0 {
		return 0, 0, errors.New("terminal size is zero")
	}
	return int(ws.Col), int(ws.Row), nil
}

func newTerminal() (*terminal, error) {
	if !isTerminal(int(os.Stdout.Fd())) {
		return nil, errors.New("stdout is not a terminal; use --once for a non-interactive snapshot")
	}
	if !isTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("stdin is not a terminal; use --once for a non-interactive snapshot")
	}
	t := &terminal{inFd: int(os.Stdin.Fd()), outFd: int(os.Stdout.Fd())}
	if err := ioctl(t.inFd, syscall.TCGETS, unsafe.Pointer(&t.saved)); err != nil {
		return nil, fmt.Errorf("read terminal state: %w", err)
	}
	raw := t.saved
	raw.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Iflag &^= syscall.IXON | syscall.ICRNL | syscall.INLCR | syscall.IGNCR
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := ioctl(t.inFd, syscall.TCSETS, unsafe.Pointer(&raw)); err != nil {
		return nil, fmt.Errorf("set raw terminal mode: %w", err)
	}
	t.active = true
	// Enter alternate screen, hide cursor, clear, and home the cursor.
	_, _ = os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[2J\x1b[H")
	return t, nil
}

func (t *terminal) Size() (int, int) {
	if width, height, err := terminalSize(t.outFd); err == nil {
		return width, height
	}
	if width, height, err := terminalSize(t.inFd); err == nil {
		return width, height
	}
	return 100, 30
}

func (t *terminal) Write(frame string) error {
	_, err := os.Stdout.WriteString(frame)
	return err
}

func (t *terminal) Restore() {
	t.once.Do(func() {
		if t.active {
			_ = ioctl(t.inFd, syscall.TCSETS, unsafe.Pointer(&t.saved))
			t.active = false
		}
		_, _ = os.Stdout.WriteString("\x1b[0m\x1b[?25h\x1b[?1049l")
	})
}
