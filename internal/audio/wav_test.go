package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// FFmpeg writing to a pipe, and recorders that stop early, leave the RIFF and data sizes at
// 0xFFFFFFFF or past the end of the file. Such WAVs were refused with "unexpected EOF".
func TestReadWAVWithUnknownSizes(t *testing.T) {
	frames := []int16{100, -100, 200, -200, 300, -300}
	data := binary.LittleEndian.AppendUint32([]byte("RIFF"), 0xFFFFFFFF)
	data = append(data, "WAVEfmt "...)
	data = binary.LittleEndian.AppendUint32(data, 16)
	data = binary.LittleEndian.AppendUint16(data, wavPCM)
	data = binary.LittleEndian.AppendUint16(data, 2)
	data = binary.LittleEndian.AppendUint32(data, 44100)
	data = binary.LittleEndian.AppendUint32(data, 44100*4)
	data = binary.LittleEndian.AppendUint16(data, 4)
	data = binary.LittleEndian.AppendUint16(data, 16)
	data = append(data, "data"...)
	data = binary.LittleEndian.AppendUint32(data, 0xFFFFFFFF)
	for _, sample := range frames {
		data = binary.LittleEndian.AppendUint16(data, uint16(sample))
	}
	data = append(data, 0x7f) // half of a frame the writer never finished
	path := filepath.Join(t.TempDir(), "piped.wav")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	samples, err := ReadWAV(path)
	if err != nil {
		t.Fatal(err)
	}
	if samples.Channels != 2 || samples.Rate != 44100 || len(samples.Data) != len(frames) {
		t.Fatalf("got %d channels at %d Hz with %d samples", samples.Channels, samples.Rate, len(samples.Data))
	}
	if want := float32(-300) / 32768; samples.Data[5] != want {
		t.Fatalf("last sample %v, want %v", samples.Data[5], want)
	}
}
