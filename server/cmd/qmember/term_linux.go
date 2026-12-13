//go:build linux

package main

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"
	"unsafe"

	"github.com/V1ct0reo/qmember/server/internal/auth"
)

// Terminal handling with the syscall package alone: golang.org/x/term is not
// an allowed dependency (ADR 0004).

func getTermios(fd uintptr) (*syscall.Termios, error) {
	var t syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TCGETS, uintptr(unsafe.Pointer(&t))); e != 0 {
		return nil, e
	}
	return &t, nil
}

func setTermios(fd uintptr, t *syscall.Termios) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TCSETS, uintptr(unsafe.Pointer(t))); e != 0 {
		return e
	}
	return nil
}

func isTerminal(f *os.File) bool {
	_, err := getTermios(f.Fd())
	return err == nil
}

// readPasswordNoEcho reads one line from the terminal f with echo off. The
// terminal's settings are restored afterwards, also when Ctrl-C or a
// termination signal ends the program during the read.
func readPasswordNoEcho(f *os.File) (string, error) {
	fd := f.Fd()
	old, err := getTermios(fd)
	if err != nil {
		return "", err
	}
	quiet := *old
	quiet.Lflag &^= syscall.ECHO
	quiet.Lflag |= syscall.ICANON | syscall.ISIG
	quiet.Iflag |= syscall.ICRNL
	if err := setTermios(fd, &quiet); err != nil {
		return "", err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		select {
		case <-sig:
			setTermios(fd, old)
			os.Exit(130)
		case <-done:
		}
	}()
	defer func() {
		signal.Stop(sig)
		close(done)
		setTermios(fd, old)
	}()
	return readLine(f)
}

// readLine reads up to a newline one byte at a time, so nothing after the
// line is consumed. A carriage return is dropped.
func readLine(f *os.File) (string, error) {
	var buf []byte
	var b [1]byte
	for {
		n, err := f.Read(b[:])
		if n == 1 {
			if b[0] == '\n' {
				return string(buf), nil
			}
			if b[0] != '\r' && len(buf) <= auth.MaxPasswordBytes {
				buf = append(buf, b[0])
			}
		}
		if errors.Is(err, io.EOF) {
			return string(buf), nil
		}
		if err != nil {
			return "", err
		}
	}
}
