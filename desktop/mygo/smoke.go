package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
)

func (s *Studio) smoke(path string) {
	var spec struct {
		Input             string
		Inputs            []string
		Output            string
		OutputDir         string
		Report            string
		Screenshot        string
		Settings          Settings
		CancelAfterFrames int
		CancelAtJob       int
		AllowFailures     bool
		KeepOpen          bool
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &spec)
	}
	if err != nil {
		log.Fatal(err)
	}
	var result *Result
	var results []*Result
	previews := 0
	_, err = s.window.Page().Eval(`new Promise(resolve=>{const check=()=>{if(window.studio&&document.getElementById('choose').onclick)resolve();else setTimeout(check,25)};check()})`)
	inputs := spec.Inputs
	if len(inputs) == 0 {
		inputs = []string{spec.Input}
	}
	if err == nil {
		_, err = s.addInputs(inputs)
		s.publishQueue()
	}
	if err == nil {
		ctx, e := s.begin()
		err = e
		if err == nil {
			items := s.queueState().Items
			jobs := []exportJob{{items[0].ID, items[0].File.Path, spec.Output}}
			if len(items) > 1 {
				jobs, err = planBatch(items, spec.OutputDir, spec.Settings)
			}
			if err != nil {
				s.finish()
			} else {
				index := 0
				results, err = s.runQueue(ctx, jobs, func(job exportJob, progress func(Progress)) (*Result, error) {
					index++
					return s.exportOne(ctx, job, spec.Settings, func(p Progress) {
						progress(p)
						if p.Preview != "" {
							previews++
						}
						if spec.CancelAfterFrames > 0 && p.Frames >= spec.CancelAfterFrames && index == max(1, spec.CancelAtJob) {
							s.stop()
						}
					})
				})
				if len(results) > 0 {
					result = results[len(results)-1]
				}
			}
		}
	}
	report := map[string]any{"result": result, "results": results, "queue": s.queueState(), "previewUpdates": previews}
	if err != nil {
		report["error"] = err.Error()
	}
	if result != nil && spec.CancelAfterFrames == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, playbackErr := s.window.Page().EvalContext(ctx, `new Promise(resolve=>{const check=()=>{const v=document.getElementById('video');if(v?.src&&!v.hidden&&!document.getElementById('settings').disabled)resolve();else setTimeout(check,25)};check()})`)
		if playbackErr == nil {
			report["playback"], playbackErr = s.window.Page().EvalContext(ctx, `(async()=>{const v=document.getElementById('video');v.muted=true;await v.play();await new Promise(resolve=>{v.addEventListener('timeupdate',resolve,{once:true})});v.pause();return {width:v.videoWidth,height:v.videoHeight,duration:v.duration,time:v.currentTime,error:v.error?.message||''}})()`)
		}
		if playbackErr != nil {
			err = playbackErr
			report["error"] = fmt.Sprint(playbackErr)
		}
		if spec.Screenshot != "" {
			if image, e := s.window.CapturePage(); e == nil {
				os.WriteFile(spec.Screenshot, image, 0644)
			}
		}
	}
	b, _ = json.MarshalIndent(report, "", "  ")
	os.WriteFile(spec.Report, b, 0644)
	if !spec.KeepOpen {
		code := 0
		if err != nil && spec.CancelAfterFrames == 0 && !spec.AllowFailures {
			code = 1
		}
		mygo.App.Exit(code)
	}
}
