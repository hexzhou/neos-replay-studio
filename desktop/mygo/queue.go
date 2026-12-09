package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

func (s *Studio) queueState() QueueState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return QueueState{Items: append([]QueueItem{}, s.queue...), Running: s.cancel != nil}
}

func (s *Studio) publishQueue() {
	if s.window != nil && !s.window.IsDestroyed() {
		_ = QueueChanged.Emit(s.window, s.queueState())
	}
}

func (s *Studio) addInputs(paths []string) (QueueState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return QueueState{}, fmt.Errorf("请先等待队列完成或停止导出")
	}
	// 先检查整批文件，避免无效拖入只添加了一部分。
	files := make([]FileInfo, 0, len(paths))
	for _, path := range paths {
		file, err := filepath.Abs(path)
		if err != nil {
			return QueueState{}, err
		}
		ext := strings.ToLower(filepath.Ext(file))
		if ext != ".yrp" && ext != ".yrp3d" {
			return QueueState{}, fmt.Errorf("%s：请选择 .yrp 或 .yrp3d 录像", filepath.Base(file))
		}
		st, err := os.Stat(file)
		if err != nil {
			return QueueState{}, err
		}
		if !st.Mode().IsRegular() || st.Size() < 8 || st.Size() > 64*1024*1024 {
			return QueueState{}, fmt.Errorf("%s：录像文件大小无效", filepath.Base(file))
		}
		files = append(files, FileInfo{filepath.Base(file), file, st.Size()})
	}
	for _, file := range files {
		duplicate := false
		for _, item := range s.queue {
			if item.File.Path == file.Path {
				duplicate = true
				break
			}
		}
		if !duplicate {
			s.nextID++
			s.queue = append(s.queue, QueueItem{ID: s.nextID, File: file, State: "waiting"})
		}
	}
	return QueueState{Items: append([]QueueItem{}, s.queue...)}, nil
}

func (s *Studio) SelectReplays(ctx context.Context) (QueueState, error) {
	if err := s.authorize(ctx); err != nil {
		return QueueState{}, err
	}
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: s.window, Title: "添加录像", Multiple: true, Filters: []mygo.FileFilter{{Name: "游戏王录像", Extensions: []string{"yrp", "yrp3d"}}}})
	if err != nil {
		return QueueState{}, err
	}
	return s.addInputs(files)
}

func (s *Studio) onFileDrop(e *mygo.FileDropEvent) {
	if _, err := s.addInputs(e.Paths); err != nil {
		s.send(Progress{Error: err.Error()})
		return
	}
	s.publishQueue()
}

func (s *Studio) UpdateQueue(ctx context.Context, id int, action string) (QueueState, error) {
	if err := s.authorize(ctx); err != nil {
		return QueueState{}, err
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return QueueState{}, fmt.Errorf("请先等待队列完成或停止导出")
	}
	for i := 0; i < len(s.queue); i++ {
		item := &s.queue[i]
		if (action == "clear" && item.State == "done") || (action == "remove" && item.ID == id) {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			i--
		} else if action == "retry" && item.ID == id && (item.State == "failed" || item.State == "done") {
			item.State, item.Error, item.Output = "waiting", "", ""
		}
	}
	s.mu.Unlock()
	return s.queueState(), nil
}

type exportJob struct {
	ID            int
	Input, Output string
}

func outputName(input string, settings Settings) string {
	return strings.TrimSuffix(filepath.Base(input), filepath.Ext(input)) + fmt.Sprintf("_%dp%d.mp4", settings.Width*9/16, settings.FPS)
}

func planBatch(items []QueueItem, dir string, settings Settings) ([]exportJob, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("请选择输出文件夹")
	}
	jobs := make([]exportJob, 0, len(items))
	reserved := map[string]bool{}
	for _, item := range items {
		name := outputName(item.File.Path, settings)
		for number := 1; ; number++ {
			candidate := name
			if number > 1 {
				candidate = strings.TrimSuffix(name, ".mp4") + fmt.Sprintf(" (%d).mp4", number)
			}
			file := filepath.Join(dir, candidate)
			_, err := os.Stat(file)
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			if os.IsNotExist(err) && !reserved[strings.ToLower(file)] {
				reserved[strings.ToLower(file)] = true
				jobs = append(jobs, exportJob{item.ID, item.File.Path, file})
				break
			}
		}
	}
	return jobs, nil
}

func (s *Studio) StartExport(ctx context.Context, settings Settings) (started bool, err error) {
	if err = s.authorize(ctx); err != nil {
		return false, err
	}
	if settings, err = settings.validated(); err != nil {
		return false, err
	}
	ctx, err = s.begin()
	if err != nil {
		return false, err
	}
	defer func() {
		if !started {
			s.finish()
		}
	}()
	items := []QueueItem{}
	for _, item := range s.queueState().Items {
		if item.State == "waiting" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return false, fmt.Errorf("请先添加待导出的录像")
	}
	dir, _ := mygo.App.Path(mygo.PathVideos)
	var jobs []exportJob
	if len(items) > 1 {
		var folders []string
		folders, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: s.window, Title: "选择视频输出文件夹", DefaultPath: dir, Directory: true, CreateDirectories: true})
		if err != nil || len(folders) == 0 {
			return false, err
		}
		jobs, err = planBatch(items, folders[0], settings)
		if err != nil {
			return false, err
		}
	} else {
		var file string
		file, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: s.window, Title: "导出视频", DefaultPath: filepath.Join(dir, outputName(items[0].File.Path, settings)), Filters: []mygo.FileFilter{{Name: "MP4 视频", Extensions: []string{"mp4"}}}})
		if err != nil || file == "" {
			return false, err
		}
		if !strings.HasSuffix(strings.ToLower(file), ".mp4") {
			file += ".mp4"
		}
		if _, err = os.Stat(file); err == nil {
			return false, fmt.Errorf("该文件已存在，请使用新文件名")
		} else if !os.IsNotExist(err) {
			return false, err
		}
		jobs = []exportJob{{items[0].ID, items[0].File.Path, file}}
	}
	s.publishQueue()
	go func() {
		if _, err := s.runQueue(ctx, jobs, func(job exportJob, progress func(Progress)) (*Result, error) {
			return s.exportOne(ctx, job, settings, progress)
		}); err != nil {
			log.Print(err)
		}
	}()
	return true, nil
}

func (s *Studio) setItem(id int, state, output, message string) {
	s.mu.Lock()
	for i := range s.queue {
		if s.queue[i].ID == id {
			s.queue[i].State, s.queue[i].Output, s.queue[i].Error = state, output, message
			break
		}
	}
	s.mu.Unlock()
	s.publishQueue()
}

// ponytail: 一个队列共用播放器服务，按顺序执行；需要并行时先隔离每个任务的输入。
func (s *Studio) runQueue(ctx context.Context, jobs []exportJob, render func(exportJob, func(Progress)) (*Result, error)) (results []*Result, err error) {
	defer func() {
		s.finish()
		s.publishQueue()
		s.send(Progress{Running: ptr(false)})
	}()
	var failures []error
	for _, job := range jobs {
		if ctx.Err() != nil {
			s.send(Progress{Phase: "已停止队列，剩余录像可继续导出"})
			return results, ctx.Err()
		}
		s.setItem(job.ID, "running", job.Output, "")
		progress := func(p Progress) {
			p.JobID = job.ID
			p.FileName = filepath.Base(job.Input)
			s.send(p)
		}
		progress(Progress{Phase: "准备导出", Percent: ptr(0), Running: ptr(true)})
		result, e := render(job, progress)
		if e != nil {
			if ctx.Err() != nil {
				s.setItem(job.ID, "waiting", "", "")
				s.send(Progress{Phase: "已停止队列，剩余录像可继续导出"})
				return results, ctx.Err()
			}
			s.setItem(job.ID, "failed", "", e.Error())
			progress(Progress{Phase: "导出失败", Error: filepath.Base(job.Input) + "：" + e.Error()})
			failures = append(failures, e)
			continue
		}
		results = append(results, result)
		s.setItem(job.ID, "done", result.Output, "")
		progress(Progress{Phase: "导出完成", Percent: ptr(100), Frames: result.Frames, Seconds: result.Duration, Elapsed: result.WallSeconds, Result: result, VideoURL: s.server.origin + fmt.Sprintf("/result?t=%d", time.Now().UnixNano())})
	}
	phase := "导出完成"
	if len(jobs) > 1 || len(failures) > 0 {
		phase = fmt.Sprintf("队列完成：%d 个成功，%d 个失败", len(results), len(failures))
	}
	s.send(Progress{Phase: phase})
	return results, errors.Join(failures...)
}
