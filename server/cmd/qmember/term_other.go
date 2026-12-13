//go:build !linux

package main

import (
	"errors"
	"os"
)

// isTerminal treats any character device as a terminal: on these platforms
// qmember cannot turn echo off, so it refuses rather than show the password.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func readPasswordNoEcho(*os.File) (string, error) {
	return "", errors.New("reading a password from a terminal without echo is only implemented on Linux; pipe it in instead")
}
