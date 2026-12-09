package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChangingReplayDoesNotReusePreviousBody(t *testing.T) {
	dir := t.TempDir()
	previous := filepath.Join(dir, "first.yrp3d")
	next := filepath.Join(dir, "second.yrp3d")
	modified := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	for file, body := range map[string]string{previous: "first replay", next: "different second replay"} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	s := &resourceServer{origin: "http://127.0.0.1:12345", input: previous}
	first := httptest.NewRecorder()
	s.serve(first, httptest.NewRequest("GET", s.origin+"/input", nil))
	s.input = next
	r := httptest.NewRequest("GET", s.origin+"/input", nil)
	r.Header.Set("If-Modified-Since", modified.Format(http.TimeFormat))
	w := httptest.NewRecorder()
	s.serve(w, r)
	if w.Code != 200 || w.Body.String() != "different second replay" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("switched replay reused stale cache: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
}

func TestServerVideoRangesAndHost(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "movie.mp4")
	os.WriteFile(file, []byte("0123456789"), 0600)
	s := &resourceServer{origin: "http://127.0.0.1:12345", output: file}
	for _, test := range []struct {
		rangeHeader, host string
		status            int
		body              string
	}{
		{"bytes=2-5", "127.0.0.1:12345", 206, "2345"},
		{"bytes=-3", "127.0.0.1:12345", 206, "789"},
		{"bytes=20-", "127.0.0.1:12345", 416, ""},
		{"", "attacker.invalid", 403, ""},
	} {
		r := httptest.NewRequest("GET", "http://"+test.host+"/result", nil)
		r.Header.Set("Range", test.rangeHeader)
		w := httptest.NewRecorder()
		s.serve(w, r)
		if w.Code != test.status {
			t.Fatalf("range %s: status %d", test.rangeHeader, w.Code)
		}
		if test.body != "" && w.Body.String() != test.body {
			t.Fatalf("body %q", w.Body.String())
		}
	}
	for _, name := range []string{"../secret", "/etc/passwd", "a/../../secret", "..\\secret"} {
		if _, err := boundedPath(dir, name); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFieldArtworkCDNFallbackAndCache(t *testing.T) {
	requests := 0
	art := "RIFF\x04\x00\x00\x00WEBP"
	s := &resourceServer{
		origin: "http://127.0.0.1:12345",
		root:   t.TempDir(), cache: t.TempDir(), pending: map[string]*pendingResource{},
		client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			requests++
			if r.URL.Path != "/neos/neos-assets/fields/56725612.webp" {
				t.Fatalf("unexpected CDN path: %s", r.URL)
			}
			if r.URL.Host == "cdntx3.moecube.com" {
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			if r.URL.Host != "cdn02.moecube.com:444" {
				t.Fatalf("unexpected CDN host: %s", r.URL.Host)
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(art))}, nil
		})},
	}
	for _, method := range []string{"GET", "HEAD", "GET"} {
		w := httptest.NewRecorder()
		s.serve(w, httptest.NewRequest(method, s.origin+"/neos-assets/fields/56725612.webp", nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/webp" {
			t.Fatalf("artwork response: %d %v", w.Code, w.Header())
		}
		if method == "GET" && w.Body.String() != art {
			t.Fatal("artwork changed while downloading or reading the cache")
		}
	}
	if requests != 4 {
		t.Fatalf("expected primary retries, secondary success, then offline cache; got %d requests", requests)
	}
	for _, name := range []string{"neos-assets/fields/not-a-card.webp", "neos-assets/fields/../private.webp", "resources/neos/neos-assets/fields/56725612.png"} {
		w := httptest.NewRecorder()
		s.serve(w, httptest.NewRequest("GET", s.origin+"/"+name, nil))
		if w.Code != 404 {
			t.Fatalf("accepted invalid artwork request: %s", name)
		}
	}
	if requests != 4 {
		t.Fatal("invalid artwork request reached the CDN")
	}
}

func TestDownloadRejectsChangedSegments(t *testing.T) {
	requests := 0
	s := &resourceServer{client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		h := make(http.Header)
		h.Set("ETag", "first")
		h.Set("Content-Range", "bytes 0-2/6")
		if requests == 2 {
			if r.Header.Get("Range") != "bytes=3-2097154" {
				t.Fatal("wrong offset")
			}
			h.Set("ETag", "changed")
			h.Set("Content-Range", "bytes 3-5/6")
		}
		return &http.Response{StatusCode: 206, Header: h, Body: io.NopCloser(strings.NewReader("abc"))}, nil
	})}}
	if _, err := s.download(context.Background(), "https://example.test/db", nil); err == nil || !strings.Contains(err.Error(), "已更新") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestCanceledResourceLeavesNoPartialFile(t *testing.T) {
	dir := t.TempDir()
	name := "ygopro-database/zh-CN/cards.cdb"
	file := filepath.Join(dir, name)
	os.MkdirAll(filepath.Dir(file), 0700)
	os.WriteFile(file, []byte("old"), 0600)
	// No cached file: cancellation must not create an incomplete resource.
	os.Remove(file)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &resourceServer{cache: dir, pending: map[string]*pendingResource{}, client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })}}
	if _, err := s.resource(ctx, name, nil); err != context.Canceled {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("partial cache file exists")
	}
}

func TestExclusiveOutputPreservesExistingFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	dest := filepath.Join(dir, "dest")
	os.WriteFile(source, []byte("new video"), 0600)
	os.WriteFile(dest, []byte("existing video"), 0600)
	if err := copyExclusive(context.Background(), source, dest); err == nil {
		t.Fatal("overwrote existing video")
	}
	b, _ := os.ReadFile(dest)
	if string(b) != "existing video" {
		t.Fatal("changed existing video")
	}
	os.Remove(dest)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyExclusive(ctx, source, dest); err != context.Canceled {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("canceled output remains")
	}
}
