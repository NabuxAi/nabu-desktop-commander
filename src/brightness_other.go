//go:build !windows

package main

import "errors"

func openDisplays() ([]physicalDisplay, func(), error) {
	return nil, nil, errors.New("monitor brightness control requires Windows")
}
