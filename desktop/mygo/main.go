package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

var ExportProgress = mygo.NewEvent[Progress]("export-progress")
var QueueChanged = mygo.NewEvent[QueueState]("queue-changed")

type Studio struct {
	mu     sync.Mutex
	window *mygo.Window
	server *resourceServer
	ffmpeg string
	cancel context.CancelFunc
	done   chan struct{}
	queue  []QueueItem
	nextID int
}

func (s *Studio) authorize(ctx context.Context) error {
	if mygo.CallerWindow(ctx) != s.window {
		return fmt.Errorf("invalid caller")
	}
	return nil
}
func (s *Studio) CancelExport(ctx context.Context) error {
	if err := s.authorize(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}
func (s *Studio) RevealExport(ctx context.Context, id int) error {
	if err := s.authorize(ctx); err != nil {
		return err
	}
	s.server.mu.Lock()
	file := s.server.output
	s.server.mu.Unlock()
	if id != 0 {
		file = ""
		s.mu.Lock()
		for _, item := range s.queue {
			if item.ID == id && item.State == "done" {
				file = item.Output
				break
			}
		}
		s.mu.Unlock()
	}
	if file != "" {
		mygo.Shell.ShowItemInFolder(file)
	}
	return nil
}
func (s *Studio) send(p Progress) {
	if os.Getenv("NEOS_EXPORT_DEBUG") != "" {
		copy := p
		copy.Preview = ""
		b, _ := json.Marshal(copy)
		log.Print(string(b))
	}
	if s.window != nil && !s.window.IsDestroyed() {
		_ = ExportProgress.Emit(s.window, p)
	}
}
func (s *Studio) begin() (context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return nil, fmt.Errorf("已有导出任务正在进行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	return ctx, nil
}
func (s *Studio) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.cancel = nil
	close(s.done)
}
func (s *Studio) exportOne(ctx context.Context, job exportJob, settings Settings, progress func(Progress)) (result *Result, err error) {
	release := mygo.Power.KeepAwake("导出录像", false)
	defer release()
	s.server.mu.Lock()
	s.server.input = job.Input
	s.server.mu.Unlock()
	resources := [][2]string{{"卡片数据库", "ygopro-database/zh-CN/cards.cdb"}, {"超先行数据库", "ygopro-super-pre/data/test-release.cdb"}, {"超先行列表", "ygopro-super-pre/data/test-release-v2.json"}, {"卡片文案", "ygopro-database/zh-CN/strings.conf"}}
	if strings.EqualFold(filepath.Ext(job.Input), ".yrp") {
		resources = append(resources, [2]string{"对局脚本", "koishipro/script-zip/script.zip"})
	}
	for _, r := range resources {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		progress(Progress{Phase: "准备" + r[0] + "，首次使用需要下载"})
		if _, err = s.server.resource(ctx, r[1], func(n int) { progress(Progress{Phase: fmt.Sprintf("下载%s：%d%%", r[0], n)}) }); err != nil {
			return nil, err
		}
	}
	result, err = exportReplay(ctx, s.server.origin, job.Output, s.ffmpeg, settings, progress)
	if err != nil {
		return nil, err
	}
	s.server.mu.Lock()
	s.server.output = result.Output
	s.server.mu.Unlock()
	return result, nil
}
func (s *Studio) stop() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		return s.done
	}
	return nil
}

func main() {
	mygo.App.SetName("NEOS Replay Studio")
	s := &Studio{}
	mygo.Bind(s)
	mygo.App.WhenReady(func() {
		if !mygo.WebViewAvailable() {
			go func() {
				mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError, Title: "缺少系统 WebView", Message: "请安装 Microsoft Edge WebView2 Runtime 后重新打开。", Detail: "https://developer.microsoft.com/microsoft-edge/webview2/"})
				mygo.App.Quit()
			}()
			return
		}
		resources, err := mygo.App.Path(mygo.PathResources)
		if err != nil {
			log.Fatal(err)
		}
		player := filepath.Join(resources, "player")
		encoder := filepath.Join(resources, "ffmpeg", "ffmpeg")
		if runtime.GOOS == "windows" {
			encoder += ".exe"
		}
		if dir := os.Getenv("NEOS_STUDIO_DEV"); dir != "" {
			player = filepath.Join(dir, "desktop", "player")
			platform, arch := runtime.GOOS, runtime.GOARCH
			if platform == "windows" {
				platform = "win32"
			}
			if arch == "amd64" {
				arch = "x64"
			}
			encoder = filepath.Join(dir, "desktop", "vendor", platform+"-"+arch, filepath.Base(encoder))
		}
		cache, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatal(err)
		}
		server, err := newServer(player, filepath.Join(cache, "resources"))
		if err != nil {
			log.Fatal(err)
		}
		s.server = server
		s.ffmpeg = encoder
		s.window = mygo.NewWindow(mygo.WindowOptions{Title: "NEOS Replay Studio", Width: 1280, Height: 840, MinWidth: 760, MinHeight: 640, BackgroundColor: "#101318", URL: server.origin + "/ui.html", Page: mygo.PageOptions{TrustedOrigins: []string{server.origin}, DevTools: mygo.DevToolsDisabled}})
		s.window.OnFileDrop(s.onFileDrop)
		s.window.OnClose(func(e *mygo.CloseEvent) {
			if done := s.stop(); done != nil {
				e.PreventDefault()
				go func() { <-done; s.window.Close() }()
			}
		})
		if spec := os.Getenv("NEOS_EXPORT_SMOKE"); spec != "" {
			s.window.Page().OnDidFinishLoad(func() { go s.smoke(spec) })
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if done := s.stop(); done != nil {
			e.PreventDefault()
			go func() { <-done; mygo.App.Quit() }()
		} else if s.server != nil {
			s.server.http.Close()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
