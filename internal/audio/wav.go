package audio

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
)

const (
	wavPCM   = 1
	wavFloat = 3
)

func ReadWAV(path string) (Samples, error) {
	return readWAVFile(context.Background(), path, nil)
}

type wavSection struct {
	start, end float64
	firstFrame int64
}

func ReadWAVSection(ctx context.Context, path string, start, end float64) (Samples, int64, error) {
	if math.IsNaN(start) || math.IsNaN(end) || math.IsInf(end, 0) || start < 0 || end <= start {
		return Samples{}, 0, fmt.Errorf("expected a finite WAVE range with 0 <= start < end")
	}
	section := wavSection{start: start, end: end}
	samples, err := readWAVFile(ctx, path, &section)
	return samples, section.firstFrame, err
}

func readWAVFile(ctx context.Context, path string, section *wavSection) (Samples, error) {
	if err := ctx.Err(); err != nil {
		return Samples{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return Samples{}, err
	}
	defer file.Close()
	result, err := readWAV(ctx, file, section)
	if err != nil {
		return Samples{}, fmt.Errorf("%s: %w", path, err)
	}
	return result, nil
}

func readWAV(ctx context.Context, file *os.File, section *wavSection) (Samples, error) {
	var header [12]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return Samples{}, err
	}
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
		return Samples{}, fmt.Errorf("expected a RIFF WAVE file")
	}
	info, err := file.Stat()
	if err != nil {
		return Samples{}, err
	}
	// A WAV written to a pipe or by a recorder that stopped early declares 0 or 0xFFFFFFFF
	// bytes, or more than the file holds: read what the file has, as players do.
	end := int64(binary.LittleEndian.Uint32(header[4:8])) + 8
	if end > info.Size() || end <= int64(len(header)) {
		end = info.Size()
	}
	var format [40]byte
	var haveFormat bool
	var data *io.SectionReader
	var length int64
	for pos := int64(len(header)); pos+8 <= end; {
		if err := ctx.Err(); err != nil {
			return Samples{}, err
		}
		if _, err := file.ReadAt(header[:8], pos); err != nil {
			return Samples{}, err
		}
		size := int64(binary.LittleEndian.Uint32(header[4:8]))
		pos += 8
		if pos+size > end {
			if string(header[:4]) != "data" {
				return Samples{}, io.ErrUnexpectedEOF
			}
			size = end - pos
		}
		switch string(header[:4]) {
		case "fmt ":
			if size < 16 {
				return Samples{}, fmt.Errorf("short WAVE format chunk")
			}
			clear(format[:])
			if _, err := file.ReadAt(format[:min(size, int64(len(format)))], pos); err != nil {
				return Samples{}, err
			}
			haveFormat = true
		case "data":
			data, length = io.NewSectionReader(file, pos, size), size
		}
		if haveFormat && data != nil {
			break
		}
		pos += size + size%2
	}
	if !haveFormat || data == nil {
		return Samples{}, fmt.Errorf("missing WAVE format or audio data")
	}
	channels := int(binary.LittleEndian.Uint16(format[2:4]))
	rate := int(binary.LittleEndian.Uint32(format[4:8]))
	align := int(binary.LittleEndian.Uint16(format[12:14]))
	bits := int(binary.LittleEndian.Uint16(format[14:16]))
	encoding := binary.LittleEndian.Uint16(format[:2])
	if encoding == 0xfffe && binary.LittleEndian.Uint16(format[16:18]) >= 22 {
		encoding = binary.LittleEndian.Uint16(format[24:26])
	}
	width := bits / 8
	if channels == 0 || rate <= 0 || width == 0 || align != width*channels {
		return Samples{}, fmt.Errorf("invalid WAVE sample rate, channels, or data size")
	}
	length -= length % int64(align) // a cut-off last frame
	var decode func([]byte) float32
	switch {
	case encoding == wavFloat && bits == 32:
		decode = func(raw []byte) float32 {
			return math.Float32frombits(binary.LittleEndian.Uint32(raw))
		}
	case encoding == wavFloat && bits == 64:
		decode = func(raw []byte) float32 {
			return float32(math.Float64frombits(binary.LittleEndian.Uint64(raw)))
		}
	case encoding == wavPCM && bits == 8:
		decode = func(raw []byte) float32 { return float32(int(raw[0])-128) / 128 }
	case encoding == wavPCM && bits == 16:
		decode = func(raw []byte) float32 { return float32(int16(binary.LittleEndian.Uint16(raw))) / 32768 }
	case encoding == wavPCM && bits == 24:
		decode = func(raw []byte) float32 {
			value := int32(raw[0])<<8 | int32(raw[1])<<16 | int32(raw[2])<<24
			return float32(value) / (1 << 31)
		}
	case encoding == wavPCM && bits == 32:
		decode = func(raw []byte) float32 { return float32(int32(binary.LittleEndian.Uint32(raw))) / (1 << 31) }
	default:
		return Samples{}, fmt.Errorf("unsupported WAVE encoding %d with %d bits", encoding, bits)
	}
	if section != nil {
		frames := length / int64(align)
		first := int64(min(float64(frames), math.Floor(section.start*float64(rate))))
		last := int64(min(float64(frames), math.Ceil(section.end*float64(rate))))
		if _, err := data.Seek(first*int64(align), io.SeekStart); err != nil {
			return Samples{}, err
		}
		section.firstFrame = first
		length = (last - first) * int64(align)
	}
	result := Samples{Rate: rate, Channels: channels, Data: make([]float32, length/int64(width))}
	buffer := make([]byte, 8192*width)
	for offset := 0; offset < len(result.Data); {
		if err := ctx.Err(); err != nil {
			return Samples{}, err
		}
		batch := min(len(result.Data)-offset, len(buffer)/width)
		if _, err := io.ReadFull(data, buffer[:batch*width]); err != nil {
			return Samples{}, err
		}
		for index := range batch {
			result.Data[offset+index] = decode(buffer[index*width : (index+1)*width])
		}
		offset += batch
	}
	return result, nil
}

func (samples Samples) WriteWAV(path string, float bool) (err error) {
	width, encoding := 3, wavPCM
	if float {
		width, encoding = 4, wavFloat
	}
	length := int64(len(samples.Data)) * int64(width)
	if samples.Rate <= 0 || samples.Channels <= 0 || samples.Channels > math.MaxUint16/width ||
		int64(samples.Rate)*int64(samples.Channels*width) > math.MaxUint32 ||
		len(samples.Data)%samples.Channels != 0 || length+(length%2)+36 > math.MaxUint32 {
		return fmt.Errorf("samples do not fit a WAVE file")
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	var header [44]byte
	copy(header[:], "RIFF")
	binary.LittleEndian.PutUint32(header[4:], uint32(length+length%2+36))
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], uint16(encoding))
	binary.LittleEndian.PutUint16(header[22:], uint16(samples.Channels))
	binary.LittleEndian.PutUint32(header[24:], uint32(samples.Rate))
	binary.LittleEndian.PutUint32(header[28:], uint32(samples.Rate*samples.Channels*width))
	binary.LittleEndian.PutUint16(header[32:], uint16(samples.Channels*width))
	binary.LittleEndian.PutUint16(header[34:], uint16(8*width))
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], uint32(length))
	if _, err := file.Write(header[:]); err != nil {
		return err
	}
	buffer := make([]byte, 8192*width)
	for offset := 0; offset < len(samples.Data); {
		batch := min(len(samples.Data)-offset, len(buffer)/width)
		for index, sample := range samples.Data[offset : offset+batch] {
			raw := buffer[index*width:]
			if float {
				binary.LittleEndian.PutUint32(raw, math.Float32bits(sample))
			} else {
				value := int32(min((1<<23)-1, max(-(1<<23), math.Floor(float64(sample)*(1<<23)))))
				raw[0], raw[1], raw[2] = byte(value), byte(value>>8), byte(value>>16)
			}
		}
		if _, err := file.Write(buffer[:batch*width]); err != nil {
			return err
		}
		offset += batch
	}
	if length%2 != 0 {
		_, err = file.Write([]byte{0})
	}
	return err
}
