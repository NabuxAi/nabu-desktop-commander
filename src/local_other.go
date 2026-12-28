//go:build !linux && !darwin

package main

import "errors"

func localGateway([]string) error {
	return errors.New("local is available on Linux and macOS; use gateway with NABULINK_ADMIN_TOKEN on this platform")
}

// Other platforms retain the desktop profile handling for browserless pairing.
func lockServerProfile(string) (func(), error) { return func() {}, nil }
