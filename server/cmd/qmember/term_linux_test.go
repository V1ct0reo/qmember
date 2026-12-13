//go:build linux

package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func ioctlPtr(fd uintptr, req uint, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(req), uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// openPty opens a pseudo-terminal pair, so the test can play the user at a
// real terminal.
func openPty(t *testing.T) (master, slave *os.File) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	var unlock int32
	if err := ioctlPtr(m.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		m.Close()
		t.Skipf("unlockpt: %v", err)
	}
	var n uint32
	if err := ioctlPtr(m.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		m.Close()
		t.Skipf("ptsname: %v", err)
	}
	s, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		t.Skipf("open pts: %v", err)
	}
	t.Cleanup(func() { s.Close(); m.Close() })
	return m, s
}

// `qmember admin set-password` at a terminal: the password is not echoed,
// and the terminal's settings come back afterwards.
func TestPasswordPromptDoesNotEcho(t *testing.T) {
	master, slave := openPty(t)
	if !isTerminal(slave) {
		t.Fatal("the pty is not a terminal")
	}
	r, w, _ := os.Pipe()
	defer r.Close()
	defer w.Close()
	if isTerminal(r) {
		t.Fatal("a pipe is a terminal")
	}
	before, err := getTermios(slave.Fd())
	if err != nil {
		t.Fatal(err)
	}
	if before.Lflag&syscall.ECHO == 0 {
		t.Skip("the new pty has echo off already")
	}

	type result struct {
		pw  string
		err error
	}
	done := make(chan result, 1)
	go func() {
		pw, err := readPasswordNoEcho(slave)
		done <- result{pw, err}
	}()
	// Wait until echo is off, then type.
	deadline := time.Now().Add(5 * time.Second)
	for {
		cur, err := getTermios(slave.Fd())
		if err == nil && cur.Lflag&syscall.ECHO == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("echo was never turned off")
		}
		time.Sleep(5 * time.Millisecond)
	}
	const secret = "pty-secret-passphrase"
	if _, err := master.Write([]byte(secret + "\n")); err != nil {
		t.Fatal(err)
	}
	var res result
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the password read did not return")
	}
	if res.err != nil || res.pw != secret {
		t.Fatalf("read %q, %v", res.pw, res.err)
	}
	after, _ := getTermios(slave.Fd())
	if after.Lflag != before.Lflag || after.Iflag != before.Iflag {
		t.Fatalf("terminal not restored: lflag %#x → %#x", before.Lflag, after.Lflag)
	}

	// Echo is on again: a marker line comes back on the master side, after
	// anything the terminal echoed during the password. The password must
	// not be in it.
	if _, err := master.Write([]byte("zz-marker\n")); err != nil {
		t.Fatal(err)
	}
	var echoed strings.Builder
	buf := make([]byte, 256)
	readDone := make(chan error, 1)
	go func() {
		for !strings.Contains(echoed.String(), "zz-marker") {
			n, err := master.Read(buf)
			echoed.Write(buf[:n])
			if err != nil {
				readDone <- err
				return
			}
		}
		readDone <- nil
	}()
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatalf("reading the echo: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no echo of the marker")
	}
	if strings.Contains(echoed.String(), secret) || strings.Contains(echoed.String(), "pty-secret") {
		t.Fatalf("the password was echoed: %q", echoed.String())
	}
}
