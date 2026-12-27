//go:build !windows

package main

import "errors"

func checkPowerShell() (string, error) { return "", errors.New("requires Windows") }
