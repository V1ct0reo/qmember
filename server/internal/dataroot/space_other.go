//go:build !linux

package dataroot

import "errors"

func freeBytes(string) (int64, error) {
	return 0, errors.New("dataroot: free-space check is implemented for Linux only")
}
