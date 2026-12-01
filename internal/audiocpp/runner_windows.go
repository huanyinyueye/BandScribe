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
	"syscall"
	"time"
)

type Runtime struct {
	dir     string
	Devices []Device
}

type Device struct {
	Backend     string `json:"backend"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (rt *Runtime) PreferredDevice() Device {
	for _, backend := range []string{"cuda", "cpu"} {
		if index := slices.IndexFunc(rt.Devices, func(device Device) bool { return device.Backend == backend }); index >= 0 {
			return rt.Devices[index]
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
		rt.Devices = response.Devices
		return rt, nil
	}
	return nil, errors.New("audio.cpp runtime not found")
}

func (rt *Runtime) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(rt.dir, "audiocpp_cli.exe"), args...)
	cmd.Env = append(os.Environ(), "PATH="+rt.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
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
