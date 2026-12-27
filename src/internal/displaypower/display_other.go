//go:build !windows

package displaypower

import "errors"

var unsupported = errors.New("display power requires Windows")

func activeTargets() (int, error)         { return 0, unsupported }
func watchSession() (func() bool, func()) { return nil, func() {} }
func sendOff() error                      { return unsupported }
