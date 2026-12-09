//go:build !darwin

package main

import (
	"context"
	"github.com/egoist/mygo"
)

func configureRenderer(w *mygo.Window) error { return nil }

func captureRenderer(ctx context.Context, w *mygo.Window) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return w.CapturePage()
}
