//go:build !darwin

package main

import "errors"

func resumeMacAgent(exe, cfg string) error { return errors.New("not macOS") }
