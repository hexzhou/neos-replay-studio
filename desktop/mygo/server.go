package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var allowedResource = regexp.MustCompile(`^(?:ygopro-database/zh-CN/(?:cards\.cdb|strings\.conf)|ygopro-super-pre/data/(?:test-release\.cdb|test-release-v2\.json|version\.txt|script/[\w.-]+\.lua|pics/\d+\.jpg)|images/ygopro-images-zh-CN/(?:\d+\.webp|field/\d+\.jpg)|neos/neos-assets/fields/\d+\.webp|koishipro/script-zip/script\.zip)$`)
var contentRange = regexp.MustCompile(`^bytes (\d+)-(\d+)/(\d+)$`)

const maxResource = 80 * 1024 * 1024

type pendingResource struct {
	done chan struct{}
	path string
	err  error
}
type resourceServer struct {
	origin, root, cache string
	http                *http.Server
	client              *http.Client
	mu                  sync.Mutex
	pending             map[string]*pendingResource
	input, output       string
}

func newServer(root, cache string) (*resourceServer, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &resourceServer{origin: "http://" + l.Addr().String(), root: root, cache: cache, client: &http.Client{Timeout: 30 * time.Second}, pending: make(map[string]*pendingResource)}
	s.http = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 10 * time.Second}
	go s.http.Serve(l)
	return s, nil
}

func boundedPath(root, name string) (string, error) {
	if strings.Contains(name, "\\") || !filepath.IsLocal(name) {
		return "", fmt.Errorf("invalid path")
	}
	return filepath.Join(root, name), nil
}

func (s *resourceServer) serve(w http.ResponseWriter, r *http.Request) {
	if "http://"+r.Host != s.origin {
		http.Error(w, "invalid host", 403)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	var file string
	var err error
	switch {
	case name == "input":
		s.mu.Lock()
		file = s.input
		s.mu.Unlock()
	case name == "result":
		s.mu.Lock()
		file = s.output
		s.mu.Unlock()
	case strings.HasPrefix(name, "resources/"):
		file, err = s.resource(r.Context(), strings.TrimPrefix(name, "resources/"), nil)
	case strings.HasPrefix(name, "neos-assets/fields/"):
		file, err = s.resource(r.Context(), "neos/"+name, nil)
	default:
		if name == "" || name == "ui.html" {
			name = "desktop/ui.html"
		}
		file, err = boundedPath(s.root, name)
	}
	if err != nil || file == "" {
		http.Error(w, "资源不可用，请检查网络后重试", 404)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		log.Print(err)
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	modified := st.ModTime()
	if name == "input" || name == "result" {
		// 路径在队列中复用，不能用秒级修改时间判断录像是否相同。
		w.Header().Set("Cache-Control", "no-store")
		modified = time.Time{}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasSuffix(file, ".wasm") {
		w.Header().Set("Content-Type", "application/wasm")
	}
	http.ServeContent(w, r, st.Name(), modified, f)
}

func (s *resourceServer) download(ctx context.Context, url string, progress func(int)) ([]byte, error) {
	var data []byte
	var total int
	var etag string
	for {
		offset := len(data)
		var res *http.Response
		var b []byte
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+2*1024*1024-1))
			res, err = s.client.Do(req)
			if err == nil {
				if res.StatusCode != 200 && res.StatusCode != 206 {
					err = fmt.Errorf("HTTP %d", res.StatusCode)
				} else {
					b, err = io.ReadAll(io.LimitReader(res.Body, maxResource+1))
				}
				res.Body.Close()
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err == nil {
				break
			}
		}
		if err != nil {
			return nil, err
		}
		if len(b) == 0 || len(b) > maxResource {
			return nil, fmt.Errorf("资源大小无效")
		}
		if res.StatusCode == 200 {
			return b, nil
		}
		if !contentRange.MatchString(res.Header.Get("Content-Range")) {
			return nil, fmt.Errorf("资源分段无效")
		}
		var start, end, size int
		fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &size)
		if start != offset || end-start+1 != len(b) || size > maxResource || end >= size {
			return nil, fmt.Errorf("资源分段不完整")
		}
		if offset > 0 && (total != size || etag != res.Header.Get("ETag")) {
			return nil, fmt.Errorf("下载期间资源已更新")
		}
		total = size
		etag = res.Header.Get("ETag")
		data = append(data, b...)
		if progress != nil {
			progress(len(data) * 100 / total)
		}
		if len(data) == total {
			return data, nil
		}
	}
}

func (s *resourceServer) resource(ctx context.Context, name string, progress func(int)) (string, error) {
	if !allowedResource.MatchString(name) {
		return "", fmt.Errorf("resource not allowed")
	}
	file, _ := boundedPath(s.cache, name)
	st, statErr := os.Stat(file)
	if statErr == nil && st.Size() > 0 && (strings.HasSuffix(name, ".webp") || strings.HasSuffix(name, ".jpg") || time.Since(st.ModTime()) < 24*time.Hour) {
		return file, nil
	}
	s.mu.Lock()
	if p, ok := s.pending[name]; ok {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-p.done:
			return p.path, p.err
		}
	}
	p := &pendingResource{done: make(chan struct{})}
	s.pending[name] = p
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.pending, name); close(p.done); s.mu.Unlock() }()
	var data []byte
	var err error
	for _, origin := range []string{"https://cdntx3.moecube.com", "https://cdn02.moecube.com:444"} {
		data, err = s.download(ctx, origin+"/"+name, progress)
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err == nil {
		err = os.MkdirAll(filepath.Dir(file), 0755)
		if err == nil {
			err = os.WriteFile(file+".tmp", data, 0644)
		}
		if err == nil {
			err = os.Rename(file+".tmp", file)
		}
		if err != nil {
			os.Remove(file + ".tmp")
		}
	}
	if ctx.Err() != nil {
		p.err = ctx.Err()
	} else if err != nil && statErr != nil {
		p.err = err
	} else {
		p.path = file
	}
	return p.path, p.err
}
