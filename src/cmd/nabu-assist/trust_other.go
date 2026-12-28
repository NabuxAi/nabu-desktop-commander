//go:build !darwin && !linux

package main

import (
	"context"
	"io"
	"os"
)

func trusted(os.FileInfo) bool { return false }

func holdLease(context.Context, *os.Root, io.Writer) error            { return os.ErrPermission }
func attachLease(context.Context, *session, context.CancelFunc) error { return os.ErrPermission }
