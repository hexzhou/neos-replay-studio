package main

import "fmt"

type Settings struct {
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	FPS          int     `json:"fps"`
	Speed        float64 `json:"speed"`
	Zoom         int     `json:"zoom"`
	Hold         int     `json:"hold"`
	Sound        bool    `json:"sound"`
	FieldArtwork bool    `json:"fieldArtwork"`
}

func (s Settings) validated() (Settings, error) {
	if (s.Width != 1920 && s.Width != 2560 && s.Width != 3840) ||
		(s.FPS != 30 && s.FPS != 60) || (s.Speed != 1 && s.Speed != 1.5 && s.Speed != 2) ||
		(s.Zoom != 100 && s.Zoom != 125 && s.Zoom != 150) || s.Hold < 1 || s.Hold > 30 {
		return s, fmt.Errorf("导出设置无效")
	}
	s.Height = s.Width * 9 / 16
	return s, nil
}

type FileInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}
type QueueItem struct {
	ID     int      `json:"id"`
	File   FileInfo `json:"file"`
	State  string   `json:"state"`
	Output string   `json:"output,omitempty"`
	Error  string   `json:"error,omitempty"`
}
type QueueState struct {
	Items   []QueueItem `json:"items"`
	Running bool        `json:"running"`
}
type Viewport struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	DPR    float64 `json:"dpr"`
}
type Initial struct {
	Cards       int      `json:"cards"`
	Backgrounds int      `json:"backgrounds"`
	Total       int      `json:"total"`
	Viewport    Viewport `json:"viewport"`
}
type FrameState struct {
	Index           int      `json:"index"`
	Total           int      `json:"total"`
	Ended           bool     `json:"ended"`
	MissingImages   int      `json:"missingImages"`
	ToolbarHidden   bool     `json:"toolbarHidden"`
	TipsHidden      bool     `json:"tipsHidden"`
	EndModalVisible bool     `json:"endModalVisible"`
	ContinueClicked bool     `json:"continueClicked"`
	SoundEvents     int      `json:"soundEvents"`
	Music           bool     `json:"music"`
	SoundEffects    bool     `json:"soundEffects"`
	FieldArtwork    bool     `json:"fieldArtwork"`
	FieldImages     int      `json:"fieldImages"`
	Viewport        Viewport `json:"viewport"`
}
type Result struct {
	Output            string     `json:"output"`
	Frames            int        `json:"frames"`
	Duration          float64    `json:"duration"`
	FinalBoardSeconds int        `json:"finalBoardSeconds"`
	Distinct          int        `json:"distinct"`
	Settings          Settings   `json:"settings"`
	Codec             string     `json:"codec"`
	Initial           Initial    `json:"initial"`
	FinalStatus       FrameState `json:"finalStatus"`
	WallSeconds       float64    `json:"wallSeconds"`
}
type Progress struct {
	JobID    int     `json:"jobId,omitempty"`
	FileName string  `json:"fileName,omitempty"`
	Phase    string  `json:"phase,omitempty"`
	Percent  *int    `json:"percent,omitempty"`
	Preview  string  `json:"preview,omitempty"`
	Frames   int     `json:"frames,omitempty"`
	Seconds  float64 `json:"seconds,omitempty"`
	Elapsed  float64 `json:"elapsed,omitempty"`
	Running  *bool   `json:"running,omitempty"`
	Error    string  `json:"error,omitempty"`
	Result   *Result `json:"result,omitempty"`
	VideoURL string  `json:"videoUrl,omitempty"`
}

func ptr[T any](v T) *T { return &v }
