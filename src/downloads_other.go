//go:build !windows

package main

import "errors"

func windowsDownloads() (string, error) { return "", errors.New("Windows required") }
