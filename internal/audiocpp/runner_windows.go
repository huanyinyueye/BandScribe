package audiocpp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Runtime struct {
	dir         string
	cublasCache string
	mu          sync.RWMutex
	devices     []Device
}

type Device struct {
	Backend     string `json:"backend"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Devices is the device list audio.cpp reported, from this launch's probe or,
// until that finishes, from the previous launch's.
func (rt *Runtime) Devices() []Device {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	return rt.devices
}

func (rt *Runtime) PreferredDevice() Device {
	devices := rt.Devices()
	for _, backend := range []string{"cuda", "cpu"} {
		if index := slices.IndexFunc(devices, func(device Device) bool { return device.Backend == backend }); index >= 0 {
			return devices[index]
		}
	}
	return Device{Backend: "cpu", Name: "CPU"}
}

func Open(ctx context.Context, candidates ...string) (*Runtime, error) {
	candidates = append([]string{os.Getenv("BANDSCRIBE_AUDIOCPP")}, candidates...)
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(filepath.Join(dir, "audiocpp_cli.exe")); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "model_specs")); err != nil || !info.IsDir() {
			continue
		}
		rt := &Runtime{dir: dir}
		// Listing devices starts CUDA and takes a second or more, so a launch with the same
		// CLI uses the previous launch's list and refreshes it in the background. Run still
		// falls back to the CPU if the GPU went away in between.
		key, cache := deviceCacheKey(dir)
		if devices, ok := readDeviceCache(cache, key); ok {
			rt.devices = devices
			go func() {
				if devices, err := rt.probe(ctx); err == nil {
					rt.mu.Lock()
					rt.devices = devices
					rt.mu.Unlock()
					writeDeviceCache(cache, key, devices)
				}
			}()
			return rt, nil
		}
		devices, err := rt.probe(ctx)
		if err != nil {
			return nil, err
		}
		rt.devices = devices
		writeDeviceCache(cache, key, devices)
		return rt, nil
	}
	return nil, errors.New("audio.cpp runtime not found")
}

func (rt *Runtime) probe(ctx context.Context) ([]Device, error) {
	probe, cancel := context.WithTimeout(ctx, time.Minute)
	data, err := rt.command(probe, "--list-devices", "--json").Output()
	cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("list audio.cpp devices: %w", err)
	}
	var response struct{ Devices []Device }
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("read audio.cpp devices: %w", err)
	}
	return response.Devices, nil
}

type deviceCache struct {
	Key     string   `json:"key"`
	Devices []Device `json:"devices"`
}

// deviceCacheKey names the CLI build: a rebuilt or replaced runtime probes again.
func deviceCacheKey(dir string) (string, string) {
	cli := filepath.Join(dir, "audiocpp_cli.exe")
	info, err := os.Stat(cli)
	cacheDir, cacheErr := os.UserCacheDir()
	if err != nil || cacheErr != nil {
		return "", ""
	}
	key := fmt.Sprintf("%s|%d|%d", cli, info.Size(), info.ModTime().UnixNano())
	return key, filepath.Join(cacheDir, "BandScribe", "audiocpp-devices.json")
}

func readDeviceCache(path, key string) ([]Device, bool) {
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var cache deviceCache
	if json.Unmarshal(data, &cache) != nil || cache.Key != key || len(cache.Devices) == 0 {
		return nil, false
	}
	return cache.Devices, true
}

func writeDeviceCache(path, key string, devices []Device) {
	if path == "" {
		return
	}
	data, err := json.Marshal(deviceCache{Key: key, Devices: devices})
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	temp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if os.WriteFile(temp, data, 0o644) != nil || os.Rename(temp, path) != nil {
		os.Remove(temp)
	}
}

func (rt *Runtime) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(rt.dir, "audiocpp_cli.exe"), args...)
	path := rt.dir
	if dir := rt.CUBLASDir(); dir != "" && dir != rt.dir {
		path += string(os.PathListSeparator) + dir
	}
	cmd.Env = append(os.Environ(), "PATH="+path+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

type Request struct {
	Task, Family, Model string
	Args                []string
	Log                 string
	Watch               []string
	Progress            func(int)
}

func (rt *Runtime) Run(ctx context.Context, req Request) (map[string]string, error) {
	if err := os.MkdirAll(filepath.Dir(req.Log), 0o755); err != nil {
		return nil, err
	}
	backends := []string{"cpu"}
	if rt.PreferredDevice().Backend == "cuda" {
		backends = []string{"cuda", "cpu"}
	}
	started := time.Now()
	var failed []error
	for _, backend := range backends {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if backend == "cuda" {
			if err := rt.EnsureCUBLAS(ctx); err != nil {
				failed = append(failed, fmt.Errorf("cuda: %w", err))
				continue
			}
		}
		for _, path := range req.Watch {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
		args := []string{"--task", req.Task, "--family", req.Family, "--model", req.Model,
			"--model-spec-override", filepath.Join(rt.dir, "model_specs"), "--backend", backend,
			"--threads", strconv.Itoa(max(1, min(16, runtime.NumCPU()-2))), "--metrics"}
		log, err := os.Create(req.Log)
		if err != nil {
			return nil, err
		}
		cmd := rt.command(ctx, append(args, req.Args...)...)
		cmd.Stdout, cmd.Stderr = log, log
		err = runProgress(cmd, req)
		closeErr := log.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", backend, err))
			continue
		}
		if closeErr != nil {
			return nil, closeErr
		}
		fields, err := readMetrics(req.Log)
		if err != nil {
			return nil, err
		}
		fields["backend"] = backend
		fields["wall_seconds"] = strconv.FormatFloat(time.Since(started).Seconds(), 'f', 2, 64)
		if len(failed) != 0 {
			fields["fallback"] = failed[0].Error()
		}
		return fields, nil
	}
	return nil, fmt.Errorf("audio.cpp %s/%s (log %s): %w", req.Task, req.Family, req.Log, errors.Join(failed...))
}

func runProgress(cmd *exec.Cmd, req Request) error {
	if len(req.Watch) == 0 || req.Progress == nil {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	previous := 0
	report := func() {
		count := 0
		for _, path := range req.Watch {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				count++
			}
		}
		if count > previous {
			previous = count
			req.Progress(count)
		}
	}
	for {
		select {
		case err := <-done:
			if err == nil {
				report()
			}
			return err
		case <-tick.C:
			report()
		}
	}
}

func readMetrics(path string) (map[string]string, error) {
	log, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	fields := map[string]string{}
	reader := bufio.NewReaderSize(log, 2048)
	for {
		line, continued, err := reader.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		if continued {
			for continued && err == nil {
				_, continued, err = reader.ReadLine()
			}
			continue
		}
		if key, value, ok := strings.Cut(string(line), "="); ok && !strings.Contains(key, " ") {
			fields[key] = value
		}
	}
	return fields, nil
}
