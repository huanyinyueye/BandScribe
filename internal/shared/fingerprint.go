// Package shared is the client side of shared corrections: users who
// transcribed the same recording see (and may apply) each other's corrected
// bars. A song is recognised by a Chromaprint fingerprint of the mix, never by
// its title, file name or audio.
package shared

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"math/bits"
	"os/exec"
	"slices"
)

// FrameSeconds is Chromaprint's step: 4096-sample frames at 11025 Hz with
// 2/3 overlap. One fingerprint value per step.
const FrameSeconds = 4096.0 / 3 / 11025

const (
	keyCount  = 8
	keyShift  = 16 // keys hash the top 16 bits of each value; the low bits flip with re-encoding
	maxValues = 1 << 16
	// A match needs this much overlapping audio and a bit error rate under
	// matchBER over it. Different songs sit near 0.5, the same recording
	// re-encoded or shifted under 0.2 (docs/e2e/2026-12-10-shared-corrections).
	minOverlapSeconds = 20.0
	matchBER          = 0.35
)

// ErrTooShort means the recording is too short to recognise.
var ErrTooShort = errors.New("recording too short to fingerprint")

// Fingerprint runs FFmpeg's chromaprint muxer (raw: little-endian uint32 per frame) over the mix.
func Fingerprint(ctx context.Context, ffmpeg, path string) ([]uint32, error) {
	if ffmpeg == "" {
		return nil, errors.New("ffmpeg not found")
	}
	var out, problem bytes.Buffer
	command := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-i", path,
		"-vn", "-f", "chromaprint", "-fp_format", "raw", "-")
	command.Stdout, command.Stderr = &out, &problem
	hideWindow(command)
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("fingerprint: %w: %s", err, bytes.TrimSpace(problem.Bytes()))
	}
	values, err := decodeRaw(out.Bytes())
	if err == nil && float64(len(values))*FrameSeconds < minOverlapSeconds {
		err = ErrTooShort
	}
	return values, err
}

func decodeRaw(data []byte) ([]uint32, error) {
	if len(data)%4 != 0 || len(data)/4 > maxValues {
		return nil, fmt.Errorf("fingerprint has %d bytes", len(data))
	}
	values := make([]uint32, len(data)/4)
	for index := range values {
		values[index] = binary.LittleEndian.Uint32(data[index*4:])
	}
	return values, nil
}

func encodeRaw(values []uint32) []byte {
	data := make([]byte, 4*len(values))
	for index, value := range values {
		binary.LittleEndian.PutUint32(data[index*4:], value)
	}
	return data
}

// Pack is the wire form: gzip'd raw values, base64.
func Pack(values []uint32) string {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	_, _ = writer.Write(encodeRaw(values))
	_ = writer.Close()
	return base64.StdEncoding.EncodeToString(buffer.Bytes())
}

func Unpack(text string) ([]uint32, error) {
	compressed, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, err
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, 4*maxValues+1))
	if err != nil {
		return nil, err
	}
	return decodeRaw(data)
}

// Keys are min-hashes over the set of coarse fingerprint values: two
// fingerprints of the same recording share most of these sets, so they share
// at least one key with high probability. They only find candidates; Match
// decides.
func Keys(values []uint32) []string {
	coarse := map[uint32]bool{}
	for _, value := range values {
		coarse[value>>keyShift] = true
	}
	keys := make([]string, 0, keyCount)
	for seed := range keyCount {
		best := uint64(math.MaxUint64)
		for value := range coarse {
			hash := fnv.New64a()
			_, _ = hash.Write([]byte{byte(seed), byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)})
			best = min(best, hash.Sum64())
		}
		var raw [8]byte
		binary.BigEndian.PutUint64(raw[:], best)
		keys = append(keys, fmt.Sprintf("%d-%s", seed, hex.EncodeToString(raw[:6])))
	}
	return keys
}

// Alignment says how two fingerprints of the same recording line up:
// a time t in the reference is t-Offset in the other one.
type Alignment struct {
	Offset  float64 `json:"offset"`  // seconds
	BER     float64 `json:"ber"`     // bit error rate over the overlap
	Overlap float64 `json:"overlap"` // seconds
}

func (alignment Alignment) Same() bool {
	return alignment.Overlap >= minOverlapSeconds && alignment.BER < matchBER
}

// Match finds the shift with the lowest bit error rate between a reference
// and another fingerprint, refined below one frame by fitting a parabola
// through the error rates at the best shift and its neighbours.
func Match(reference, other []uint32) Alignment {
	minFrames := int(math.Ceil(minOverlapSeconds / FrameSeconds))
	rates := map[int]float64{}
	best, bestShift := Alignment{BER: 1}, 0
	// reference[i] lines up with other[i-shift]
	for shift := -(len(other) - minFrames); shift <= len(reference)-minFrames; shift++ {
		first, last := max(0, shift), min(len(reference), len(other)+shift)
		if last-first < minFrames {
			continue
		}
		errors := 0
		for index := first; index < last; index++ {
			errors += bits.OnesCount32(reference[index] ^ other[index-shift])
		}
		rate := float64(errors) / float64(32*(last-first))
		rates[shift] = rate
		if rate < best.BER {
			best, bestShift = Alignment{BER: rate, Overlap: float64(last-first) * FrameSeconds}, shift
		}
	}
	fraction := 0.0
	before, okBefore := rates[bestShift-1]
	after, okAfter := rates[bestShift+1]
	if curve := before - 2*best.BER + after; okBefore && okAfter && curve > 0 {
		fraction = max(-0.5, min(0.5, (before-after)/(2*curve)))
	}
	best.Offset = (float64(bestShift) + fraction) * FrameSeconds
	return best
}

// Similar returns how many keys two key sets share.
func Similar(a, b []string) int {
	count := 0
	for _, key := range a {
		if slices.Contains(b, key) {
			count++
		}
	}
	return count
}
