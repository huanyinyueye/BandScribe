package main

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"bandscribe/internal/gui"
	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo"
)

//go:embed icon.png
var windowIcon []byte

func main() {
	if cache, err := os.UserCacheDir(); err == nil {
		dir := filepath.Join(cache, "BandScribe")
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if file, err := os.Create(filepath.Join(dir, "backend.log")); err == nil {
				defer file.Close()
				log.SetOutput(file)
			}
		}
	}
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	root := pipeline.AppRoot()
	dist := filepath.Join(root, "gui", "dist")
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runtime, err := pipeline.Open(ctx, root)
	if err != nil {
		return err
	}
	defer runtime.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	host := listener.Addr().String()
	backend, err := gui.Open(runtime, os.Getenv("BANDSCRIBE_PROJECTS"), dist, host)
	if err != nil {
		return err
	}
	defer backend.Close()
	var requests sync.RWMutex
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.RLock()
			defer requests.RUnlock()
			if ctx.Err() != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			backend.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()
	defer func() {
		cancel()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := server.Shutdown(shutdown); err != nil {
			log.Print(err)
			server.Close()
		}
		requests.Lock()
		requests.Unlock()
	}()
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title: "BandScribe", Width: 1400, Height: 900, URL: "http://" + host,
		})
		if err := window.SetIcon(windowIcon); err != nil {
			log.Printf("Set window icon: %v", err)
		}
	})
	log.Print("Desktop listening on http://" + host)
	return mygo.App.Run()
}
