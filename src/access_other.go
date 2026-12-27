//go:build !windows

package main

import (
	"context"
	"errors"
)

func runPanelAccess() error { return errors.New("interactive Windows desktop required") }
func runAccess() error      { return errors.New("interactive Windows desktop required") }

func accessDiagnostics(context.Context, string) accessOutput { return accessFail("Windows required") }
