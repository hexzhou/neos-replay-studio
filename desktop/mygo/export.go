package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/image/draw"
)

// WKWebView suspends display RAF callbacks in hidden windows. During setup and
// after the controlled clock is restored, use a task-backed RAF. CapturePage
// flushes each frame's layout; recording itself advances the clock explicitly.
const nativePreload = `window.nativeExport=true;
const pending=new Map();let sequence=0;
window.requestAnimationFrame=fn=>{const id=++sequence;pending.set(id,setTimeout(()=>{pending.delete(id);fn(performance.now())},16));return id};
window.cancelAnimationFrame=id=>{if(pending.has(id)){clearTimeout(pending.get(id));pending.delete(id)}};
// This page is an active, explicitly clocked render target. The duel's usual
// background-tab shortcuts must not skip its presentation delays or effects.
Object.defineProperties(document,{hidden:{configurable:true,get:()=>false},visibilityState:{configurable:true,get:()=>"visible"}});
const tasks=[];const channel=new MessageChannel();channel.port1.onmessage=()=>tasks.shift()?.();
window.exportNextTask=()=>new Promise(resolve=>{tasks.push(resolve);channel.port2.postMessage(0)});
window.addEventListener('error',e=>window.rendererError=e.message);
window.addEventListener('unhandledrejection',e=>window.rendererError=String(e.reason));`

func evalJSON[T any](ctx context.Context, p *mygo.Page, code string) (out T, err error) {
	v, err := p.EvalContext(ctx, code)
	if err != nil {
		return out, err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}

func waitPlayer(ctx context.Context, p *mygo.Page) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for {
		ready, err := evalJSON[struct {
			Ready bool   `json:"ready"`
			Error string `json:"error"`
		}](ctx, p, `({ready:!!window.replayExporter,error:window.rendererError||""})`)
		if err != nil {
			return err
		}
		if ready.Error != "" {
			return fmt.Errorf("播放器启动失败：%s", ready.Error)
		}
		if ready.Ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func command(ctx context.Context, ffmpeg string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	prepareProcess(cmd)
	return cmd
}
func runEncoder(ctx context.Context, ffmpeg string, args ...string) error {
	b, err := command(ctx, ffmpeg, args...).CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("视频编码失败：%w %s", err, b)
	}
	return nil
}
func selectEncoder(ctx context.Context, ffmpeg string, s Settings) (string, error) {
	codecs := []string{"h264_nvenc", "h264_qsv", "h264_amf"}
	if runtime.GOOS == "darwin" {
		codecs = []string{"h264_videotoolbox"}
	}
	for _, codec := range codecs {
		probe, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := runEncoder(probe, ffmpeg, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("color=size=%dx%d:rate=%d", s.Width, s.Height, s.FPS), "-frames:v", "1", "-c:v", codec, "-f", "null", "-")
		cancel()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil {
			return codec, nil
		}
	}
	return "libx264", nil
}

func exportReplay(ctx context.Context, origin, output, ffmpeg string, raw Settings, progress func(Progress)) (result *Result, err error) {
	s, err := raw.validated()
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(output), ".neos-export-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	started := time.Now()
	w := mygo.NewWindow(mygo.WindowOptions{Title: "NEOS renderer", Width: 1920, Height: 1080, UseContentSize: true, Hidden: true, Page: mygo.PageOptions{ZoomFactor: 1, PreloadScript: nativePreload, TrustedOrigins: []string{origin}, DevTools: mygo.DevToolsDisabled}})
	defer w.Destroy()
	if err = configureRenderer(w); err != nil {
		return nil, err
	}
	stopDestroy := context.AfterFunc(ctx, func() { w.Destroy() })
	defer stopDestroy()
	p := w.Page()
	if err = p.LoadURL(origin + "/desktop-render.html"); err != nil {
		return nil, err
	}
	if err = waitPlayer(ctx, p); err != nil {
		return nil, err
	}
	dpr, err := evalJSON[float64](ctx, p, "devicePixelRatio")
	if err != nil {
		return nil, err
	}
	if dpr <= 0 {
		return nil, fmt.Errorf("无法读取设备像素比例")
	}
	contentWidth := int(math.Round(float64(s.Width) / dpr))
	contentHeight := int(math.Round(float64(s.Height) / dpr))
	w.SetContentSize(contentWidth, contentHeight)
	p.SetZoomFactor(float64(contentWidth) / 1920 * float64(s.Zoom) / 100)
	prepareCtx, prepareCancel := context.WithTimeout(ctx, 10*time.Minute)
	defer prepareCancel()
	pollCtx, stopPoll := context.WithCancel(prepareCtx)
	go func() {
		ticker := time.NewTicker(600 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				phase, e := evalJSON[string](pollCtx, p, "window.replayExporter.phase")
				if e == nil {
					progress(Progress{Phase: phase, Elapsed: time.Since(started).Seconds()})
				}
			}
		}
	}()
	settingsJSON, _ := json.Marshal(s)
	initial, err := evalJSON[Initial](prepareCtx, p, "window.replayExporter.prepare("+string(settingsJSON)+")")
	stopPoll()
	if err != nil {
		return nil, err
	}
	if math.Abs(initial.Viewport.Width-192000/float64(s.Zoom)) > 1 || math.Abs(initial.Viewport.Height-108000/float64(s.Zoom)) > 1 {
		return nil, fmt.Errorf("页面缩放未达到设定值：%+v", initial.Viewport)
	}
	snapshot := func() ([]byte, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		b, e := captureRenderer(ctx, w)
		if e != nil {
			return nil, e
		}
		im, _, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil {
			return nil, e
		}
		if im.Width != s.Width || im.Height != s.Height {
			return nil, fmt.Errorf("原生截图尺寸 %d×%d 与目标 %d×%d 不符", im.Width, im.Height, s.Width, s.Height)
		}
		return b, nil
	}
	first, err := snapshot()
	if err != nil {
		return nil, err
	}
	_, frameFormat, err := image.DecodeConfig(bytes.NewReader(first))
	if err != nil {
		return nil, err
	}
	if frameFormat == "jpeg" {
		frameFormat = "mjpeg"
	}
	codec, err := selectEncoder(ctx, ffmpeg, s)
	if err != nil {
		return nil, err
	}
	video := filepath.Join(tmp, "body.mp4")
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "image2pipe", "-framerate", strconv.Itoa(s.FPS), "-c:v", frameFormat, "-i", "pipe:0", "-an", "-vf", "scale=in_range=full:out_range=limited:out_color_matrix=bt709", "-c:v", codec}
	if codec == "libx264" {
		args = append(args, "-preset", "fast", "-crf", "18")
	} else {
		args = append(args, "-b:v", fmt.Sprintf("%dM", int(math.Round(float64(s.Width*s.Height)/float64(3840*2160)*45))))
	}
	args = append(args, "-pix_fmt", "yuv420p", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-fps_mode", "cfr", "-video_track_timescale", strconv.Itoa(s.FPS*1000), video)
	encoder := command(ctx, ffmpeg, args...)
	var stderr bytes.Buffer
	encoder.Stderr = &stderr
	pipe, err := encoder.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err = encoder.Start(); err != nil {
		return nil, err
	}
	waited := false
	defer func() {
		pipe.Close()
		if !waited {
			encoder.Process.Kill()
			encoder.Wait()
		}
	}()
	frames, distinct := 0, 0
	var lastHash [32]byte
	var final FrameState
	ended := false
	lastPreview := time.Time{}
	write := func(b []byte) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, e := pipe.Write(b)
		if e == nil {
			frames++
		}
		return e
	}
	preview := func(b []byte, state FrameState, phase string) error {
		im, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			return e
		}
		small := image.NewRGBA(image.Rect(0, 0, 960, 540))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), im, im.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if e = jpeg.Encode(&buf, small, &jpeg.Options{Quality: 80}); e != nil {
			return e
		}
		progress(Progress{Phase: phase, Frames: frames, Seconds: float64(frames) / float64(s.FPS), Percent: ptr(min(97, state.Index*97/max(1, state.Total))), Elapsed: time.Since(started).Seconds(), Preview: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())})
		return nil
	}
	if err = preview(first, FrameState{}, "逐帧导出"); err != nil {
		return nil, err
	}
	for frame := 0; frame < s.FPS*7200; frame++ {
		frameStart := time.Now()
		state, e := evalJSON[FrameState](ctx, p, fmt.Sprintf("window.replayExporter.tick(%d)", frame))
		tickDone := time.Now()
		if e != nil {
			return nil, e
		}
		if state.Ended {
			ended = true
			break
		}
		b, e := snapshot()
		if os.Getenv("NEOS_EXPORT_DEBUG") != "" && frame < 5 {
			log.Printf("frame %d tick=%s capture=%s", frame, tickDone.Sub(frameStart), time.Since(tickDone))
		}
		if e != nil {
			return nil, e
		}
		hash := sha256.Sum256(b)
		if hash != lastHash {
			distinct++
		}
		lastHash = hash
		if e = write(b); e != nil {
			return nil, fmt.Errorf("编码器写入失败：%w", e)
		}
		if time.Since(lastPreview) > 500*time.Millisecond {
			if e = preview(b, state, "逐帧导出"); e != nil {
				return nil, e
			}
			lastPreview = time.Now()
		}
	}
	if !ended {
		return nil, fmt.Errorf("录像未在时限内结束")
	}
	final, err = evalJSON[FrameState](ctx, p, "window.replayExporter.finish()")
	if err != nil {
		return nil, err
	}
	if final.MissingImages != 0 || final.EndModalVisible || !final.ToolbarHidden || !final.TipsHidden {
		return nil, fmt.Errorf("终场画面未准备完成：%+v", final)
	}
	if final.FieldArtwork != s.FieldArtwork || (!s.FieldArtwork && final.FieldImages != 0) {
		return nil, fmt.Errorf("场地背景设置未生效")
	}
	b, err := snapshot()
	if err != nil {
		return nil, err
	}
	if err = preview(b, final, "保留终场"); err != nil {
		return nil, err
	}
	for i := 0; i < s.FPS*s.Hold; i++ {
		if err = write(b); err != nil {
			return nil, err
		}
	}
	pipe.Close()
	err = encoder.Wait()
	waited = true
	if err != nil {
		return nil, fmt.Errorf("视频编码失败：%w %s", err, stderr.String())
	}
	progress(Progress{Phase: "合成音效", Percent: ptr(98), Seconds: float64(frames) / float64(s.FPS)})
	duration := float64(frames) / float64(s.FPS)
	audio, err := evalJSON[string](ctx, p, fmt.Sprintf("window.replayExporter.renderAudio(%f)", duration))
	if err != nil {
		return nil, err
	}
	wav, err := base64.StdEncoding.DecodeString(audio)
	if err != nil {
		return nil, err
	}
	wavPath := filepath.Join(tmp, "effects.wav")
	if err = os.WriteFile(wavPath, wav, 0600); err != nil {
		return nil, err
	}
	resultPath := filepath.Join(tmp, "result.mp4")
	if err = runEncoder(ctx, ffmpeg, "-v", "error", "-y", "-i", video, "-i", wavPath, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-t", strconv.FormatFloat(duration, 'f', 6, 64), "-movflags", "+faststart", "-video_track_timescale", strconv.Itoa(s.FPS*1000), resultPath); err != nil {
		return nil, err
	}
	if err = copyExclusive(ctx, resultPath, output); err != nil {
		return nil, err
	}
	return &Result{Output: output, Frames: frames, Duration: duration, FinalBoardSeconds: s.Hold, Distinct: distinct, Settings: s, Codec: codec, Initial: initial, FinalStatus: final, WallSeconds: time.Since(started).Seconds()}, nil
}

func copyExclusive(ctx context.Context, source, dest string) (err error) {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	defer func() {
		out.Close()
		if err != nil {
			os.Remove(dest)
		}
	}()
	buf := make([]byte, 1024*1024)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, e := in.Read(buf)
		if n > 0 {
			if _, err = out.Write(buf[:n]); err != nil {
				return err
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
	}
	return out.Close()
}
