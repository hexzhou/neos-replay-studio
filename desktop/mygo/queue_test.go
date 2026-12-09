package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func queueFixtures(t *testing.T) (*Studio, []string) {
	t.Helper()
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "中文录像.yrp3d"), filepath.Join(dir, "另一个录像.YRP"), filepath.Join(dir, "第三个.yrp3d")}
	for _, file := range files {
		if err := os.WriteFile(file, []byte("replay fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return &Studio{server: &resourceServer{input: "active.yrp", output: "previous.mp4"}}, files
}

func TestQueueSelection(t *testing.T) {
	s, files := queueFixtures(t)
	state, err := s.addInputs([]string{files[0], files[1], files[0]})
	if err != nil || len(state.Items) != 2 || state.Items[0].File.Name != "中文录像.yrp3d" || state.Items[1].File.Size != 14 {
		t.Fatalf("incorrect batch selection: %+v, %v", state, err)
	}
	directory := filepath.Join(t.TempDir(), "folder.yrp")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	short := filepath.Join(t.TempDir(), "empty.yrp")
	if err := os.WriteFile(short, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{directory, short, "video.mp4", "missing.yrp"} {
		if _, err := s.addInputs([]string{files[2], invalid}); err == nil {
			t.Fatalf("accepted invalid batch: %s", invalid)
		}
		if !reflect.DeepEqual(s.queueState(), state) {
			t.Fatal("invalid batch partially changed the queue")
		}
	}
	ctx, err := s.begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addInputs([]string{files[2]}); err == nil {
		t.Fatal("changed queue during export")
	}
	if _, err := s.UpdateQueue(context.Background(), 1, "remove"); err == nil {
		t.Fatal("removed an active queue item")
	}
	if ctx.Err() != nil || s.server.input != "active.yrp" || s.server.output != "previous.mp4" {
		t.Fatal("queue selection interrupted active input or previous output")
	}
	s.finish()
	if _, err := s.addInputs([]string{files[2]}); err != nil || len(s.queueState().Items) != 3 {
		t.Fatal("could not append after export")
	}
}

func TestBatchNamesAndSequentialFailure(t *testing.T) {
	s, files := queueFixtures(t)
	// Different directories and replay extensions can have identical output names.
	other := filepath.Join(t.TempDir(), "中文录像.yrp")
	if err := os.WriteFile(other, []byte("replay fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := s.addInputs([]string{files[0], other, files[2]})
	dir := t.TempDir()
	settings := Settings{Width: 3840, FPS: 60}
	existing := filepath.Join(dir, "中文录像_2160p60.mp4")
	if err := os.WriteFile(existing, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	jobs, err := planBatch(state.Items, dir, settings)
	if err != nil || !strings.HasSuffix(jobs[0].Output, " (2).mp4") || !strings.HasSuffix(jobs[1].Output, " (3).mp4") {
		t.Fatalf("output names collided: %+v, %v", jobs, err)
	}
	ctx, _ := s.begin()
	called := []int{}
	failure := errors.New("bad replay")
	results, err := s.runQueue(ctx, jobs, func(job exportJob, progress func(Progress)) (*Result, error) {
		called = append(called, job.ID)
		state := s.queueState()
		for _, item := range state.Items {
			if (item.State == "running") != (item.ID == job.ID) || !state.Running {
				t.Fatal("more than one renderer ran or queue unlocked too early")
			}
		}
		if job.ID == 2 {
			return nil, failure
		}
		return &Result{Output: job.Output}, nil
	})
	if !errors.Is(err, failure) || !reflect.DeepEqual(called, []int{1, 2, 3}) || len(results) != 2 {
		t.Fatalf("failure stopped remaining jobs: %v, %v", called, err)
	}
	state = s.queueState()
	if state.Running || state.Items[0].State != "done" || state.Items[1].State != "failed" || state.Items[2].State != "done" {
		t.Fatalf("wrong final queue: %+v", state)
	}
	b, _ := os.ReadFile(existing)
	if string(b) != "keep me" {
		t.Fatal("existing output was modified")
	}
	if _, err := s.UpdateQueue(context.Background(), 2, "retry"); err != nil || s.queueState().Items[1].State != "waiting" {
		t.Fatal("failed job could not be retried")
	}
	state, _ = s.UpdateQueue(context.Background(), 0, "clear")
	if len(state.Items) != 1 || state.Items[0].ID != 2 {
		t.Fatal("clearing finished jobs removed a pending retry")
	}
}

func TestQueueCancelPreservesCompletedAndPending(t *testing.T) {
	s, files := queueFixtures(t)
	state, _ := s.addInputs(files)
	jobs, _ := planBatch(state.Items, t.TempDir(), Settings{Width: 1920, FPS: 30})
	ctx, _ := s.begin()
	called := []int{}
	results, err := s.runQueue(ctx, jobs, func(job exportJob, progress func(Progress)) (*Result, error) {
		called = append(called, job.ID)
		if job.ID == 2 {
			s.stop()
			return nil, ctx.Err()
		}
		return &Result{Output: job.Output}, nil
	})
	state = s.queueState()
	if !errors.Is(err, context.Canceled) || len(results) != 1 || !reflect.DeepEqual(called, []int{1, 2}) || state.Running || state.Items[0].State != "done" || state.Items[1].State != "waiting" || state.Items[2].State != "waiting" {
		t.Fatalf("cancel did not preserve completed and remaining jobs: %+v, %v", state, err)
	}
	select {
	case <-s.done:
	default:
		t.Fatal("queue did not release shutdown wait")
	}
	ctx, err = s.begin()
	if err != nil {
		t.Fatal("could not resume queue")
	}
	_, err = s.runQueue(ctx, jobs[1:], func(job exportJob, progress func(Progress)) (*Result, error) {
		return &Result{Output: job.Output}, nil
	})
	if err != nil || s.queueState().Items[2].State != "done" {
		t.Fatal("remaining jobs did not finish")
	}
}
