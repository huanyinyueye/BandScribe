package gui

import (
	"context"
	"fmt"
	"os"
	"sync"

	"bandscribe/internal/audio"
)

// signalCache keeps the waveforms and envelopes drawn from a project's audio, so reopening a
// project or a stem does not decode and hash the whole file again. Entries are keyed by the
// file's size and modification time, so a replaced input or a rerun's new stems miss the cache.
// At most two files decode at once: the stems page asks for every stem together, and each
// decoded five-minute stem holds about 100 MB until its envelope is done.
type signalCache struct {
	mu      sync.Mutex
	entries map[string]*signalEntry
	order   []string
	decodes chan struct{}
}

type signalEntry struct {
	done  chan struct{}
	value object
	err   error
}

const signalCacheSize = 48

func newSignalCache() *signalCache {
	return &signalCache{entries: map[string]*signalEntry{}, decodes: make(chan struct{}, 2)}
}

// get returns compute's result for the decoded file at path. variant separates results drawn
// from the same file (a waveform, or an envelope at some rate).
func (cache *signalCache) get(ctx context.Context, path, variant string, decode func(context.Context, string) (audio.Input, error),
	compute func(audio.Input) object) (object, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s|%d|%d|%s", path, info.Size(), info.ModTime().UnixNano(), variant)
	cache.mu.Lock()
	entry, found := cache.entries[key]
	if !found {
		entry = &signalEntry{done: make(chan struct{})}
		cache.entries[key] = entry
		cache.order = append(cache.order, key)
		if len(cache.order) > signalCacheSize {
			delete(cache.entries, cache.order[0])
			cache.order = cache.order[1:]
		}
	}
	cache.mu.Unlock()
	if found {
		select {
		case <-entry.done:
			if entry.err == nil {
				return entry.value, nil
			}
			// The request that computed it failed (it may have been cancelled): try again.
			cache.forget(key, entry)
			return cache.compute(ctx, path, decode, compute)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	entry.value, entry.err = cache.compute(ctx, path, decode, compute)
	close(entry.done)
	if entry.err != nil {
		cache.forget(key, entry)
	}
	return entry.value, entry.err
}

func (cache *signalCache) compute(ctx context.Context, path string, decode func(context.Context, string) (audio.Input, error),
	compute func(audio.Input) object) (object, error) {
	select {
	case cache.decodes <- struct{}{}:
		defer func() { <-cache.decodes }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	signal, err := decode(ctx, path)
	if err != nil {
		return nil, err
	}
	return compute(signal), nil
}

func (cache *signalCache) forget(key string, entry *signalEntry) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries[key] == entry {
		delete(cache.entries, key)
		for index, name := range cache.order {
			if name == key {
				cache.order = append(cache.order[:index], cache.order[index+1:]...)
				break
			}
		}
	}
}

func (server *Server) decodeSignal(ctx context.Context, path string) (audio.Input, error) {
	return server.runtime.Decode(ctx, path, false)
}
