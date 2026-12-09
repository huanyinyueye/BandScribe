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
	"unsafe"

	"bandscribe/internal/appdata"
	"bandscribe/internal/gui"
	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

//go:embed icon.png
var windowIcon []byte

// logoImage is the mascot drawn in the rail and the tray panel.
var logoImage = func() ui.ImageSource {
	src, err := ui.DecodeImage(windowIcon)
	if err != nil {
		panic(err)
	}
	return src
}()

// launched is when the process started, for the startup timings in backend.log.
var launched = time.Now()

func main() {
	var logPath string
	if dir, err := appdata.Root(); err == nil {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if file, err := os.Create(filepath.Join(dir, "backend.log")); err == nil {
				defer file.Close()
				log.SetOutput(file)
				logPath = file.Name()
			}
		}
	}
	go appdata.SweepTemp()
	if err := run(); err != nil {
		log.Print(err)
		message := err.Error()
		if logPath != "" {
			message += "\r\n\r\n" + tr("desktop.logDetails", "path", logPath)
		}
		// Run failed before or while MyGo opened a window, so none of our own
		// dialogs can show: the system's message box is the only way left to say
		// why. Backend failures after the window opens show in the app instead.
		nativeMessage(0, tr("desktop.startFailed"), message, 0x10)
		os.Exit(1)
	}
}

func nativeMessage(owner uintptr, title, message string, style uintptr) uintptr {
	caption, _ := windows.UTF16PtrFromString(title)
	text, _ := windows.UTF16PtrFromString(message)
	result, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(
		owner, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(caption)), style,
	)
	if result == 0 {
		log.Printf("Show native dialog: %v", err)
	}
	return result
}

func run() error {
	ctx, cancel := context.WithCancel(context.Background())
	app := &desktopApp{ctx: ctx, tab: "import", recentLimit: 12}
	mygo.BindAs("BandScribePanel", &panelBridge{app: app})
	loadAppearance()
	loadFlow()
	mygo.App.WhenReady(func() {
		app.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "BandScribe", Width: 1400, Height: 900, MinWidth: 740, MinHeight: 540,
			Content: ui.View(app.view),
		})
		if err := app.window.SetIcon(windowIcon); err != nil {
			log.Printf("Set window icon: %v", err)
		}
		log.Printf("Window shown %s after launch", time.Since(launched).Round(time.Millisecond))
		app.window.OnClose(app.close)
		app.window.OnFileDrop(func(event *mygo.FileDropEvent) {
			if app.api != nil && (app.tab == "import" || app.tab == "queue") {
				app.acceptAudio(event.Paths, app.tab == "queue")
			}
		})
		mygo.App.OnNotificationClick(app.openNotified)
		app.startTray()
		app.initialize()
	})
	err := mygo.App.Run()
	cancel()
	app.work.Wait()
	if app.api != nil {
		app.api.close()
	}
	return err
}

func startBackend(ctx context.Context) (*desktopAPI, error) {
	root := pipeline.AppRoot()
	dist := filepath.Join(root, "gui", "dist")
	runtime, err := pipeline.Open(ctx, root)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		runtime.Close()
		return nil, err
	}
	host := listener.Addr().String()
	backend, err := gui.Open(runtime, os.Getenv("BANDSCRIBE_PROJECTS"), dist, host)
	if err != nil {
		listener.Close()
		runtime.Close()
		return nil, err
	}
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
	close := func() {
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := server.Shutdown(shutdown); err != nil {
			log.Print(err)
			server.Close()
		}
		requests.Lock()
		defer requests.Unlock()
		backend.Close()
		runtime.Close()
	}
	log.Printf("Desktop listening on http://%s, %s after launch", host, time.Since(launched).Round(time.Millisecond))
	return &desktopAPI{base: "http://" + host, dist: dist, close: close,
		client: &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4}}}, nil
}
