//go:build darwin

package main

import (
	"context"
	"fmt"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"log"
	"os"
	"time"
	"unsafe"
)

// This opt-in setting belongs to the exporter, not to every MyGo window.
// WKPreferences.inactiveSchedulingPolicy is public API on macOS 14+.
func configureRenderer(w *mygo.Window) error {
	var err error
	mygo.RunOnMain(func() {
		view := objc.ID(w.NativeHandle()).Send(objc.RegisterName("contentView"))
		children := view.Send(objc.RegisterName("subviews"))
		for i := uintptr(0); i < uintptr(children.Send(objc.RegisterName("count"))); i++ {
			child := children.Send(objc.RegisterName("objectAtIndex:"), i)
			if !objc.Send[bool](child, objc.RegisterName("isKindOfClass:"), objc.GetClass("WKWebView")) {
				continue
			}
			prefs := child.Send(objc.RegisterName("configuration")).Send(objc.RegisterName("preferences"))
			selector := objc.RegisterName("setInactiveSchedulingPolicy:")
			if objc.Send[bool](prefs, objc.RegisterName("respondsToSelector:"), selector) {
				prefs.Send(selector, uintptr(2))
			} // WKInactiveSchedulingPolicyNone
			return
		}
		err = fmt.Errorf("未找到原生录像渲染视图")
	})
	return err
}

// WKWebView snapshots include the latest software-rendered page state.
// Encode directly as JPEG to avoid PNG's substantial per-frame compression
// cost. The export clock advances before each call and no screen capture is used.
func captureRenderer(ctx context.Context, w *mygo.Window) ([]byte, error) {
	started := time.Now()
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	mygo.RunOnMain(func() {
		pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
		defer pool.Send(objc.RegisterName("drain"))
		children := objc.ID(w.NativeHandle()).Send(objc.RegisterName("contentView")).Send(objc.RegisterName("subviews"))
		var view objc.ID
		for i := uintptr(0); i < uintptr(children.Send(objc.RegisterName("count"))); i++ {
			child := children.Send(objc.RegisterName("objectAtIndex:"), i)
			if objc.Send[bool](child, objc.RegisterName("isKindOfClass:"), objc.GetClass("WKWebView")) {
				view = child
				break
			}
		}
		if view == 0 {
			done <- result{err: fmt.Errorf("渲染视图已关闭")}
			return
		}
		config := objc.ID(objc.GetClass("WKSnapshotConfiguration")).Send(objc.RegisterName("new"))
		defer config.Send(objc.RegisterName("release"))
		config.Send(objc.RegisterName("setAfterScreenUpdates:"), false)
		block := objc.NewBlock(func(_ objc.Block, img objc.ID, nativeErr objc.ID) {
			if os.Getenv("NEOS_CAPTURE_DEBUG") != "" {
				log.Printf("native snapshot callback %s", time.Since(started))
			}
			if nativeErr != 0 || img == 0 {
				done <- result{err: fmt.Errorf("原生截图失败")}
				return
			}
			pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
			defer pool.Send(objc.RegisterName("drain"))
			tiff := img.Send(objc.RegisterName("TIFFRepresentation"))
			rep := objc.ID(objc.GetClass("NSBitmapImageRep")).Send(objc.RegisterName("imageRepWithData:"), tiff)
			quality := objc.ID(objc.GetClass("NSNumber")).Send(objc.RegisterName("numberWithDouble:"), float64(0.95))
			key := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "NSImageCompressionFactor")
			properties := objc.ID(objc.GetClass("NSDictionary")).Send(objc.RegisterName("dictionaryWithObject:forKey:"), quality, key)
			data := rep.Send(objc.RegisterName("representationUsingType:properties:"), uintptr(3), properties)
			if os.Getenv("NEOS_CAPTURE_DEBUG") != "" {
				log.Printf("native JPEG done %s", time.Since(started))
			}
			n := int(data.Send(objc.RegisterName("length")))
			if n == 0 {
				done <- result{err: fmt.Errorf("截图为空")}
				return
			}
			address := objc.Send[unsafe.Pointer](data, objc.RegisterName("bytes"))
			done <- result{data: append([]byte(nil), unsafe.Slice((*byte)(address), n)...)}
		})
		defer block.Release()
		view.Send(objc.RegisterName("takeSnapshotWithConfiguration:completionHandler:"), config, block)
	})
	select {
	case r := <-done:
		return r.data, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(30 * time.Second):
		return nil, fmt.Errorf("原生截图超时")
	}
}
