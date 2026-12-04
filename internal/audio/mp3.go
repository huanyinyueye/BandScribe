package audio

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// readFFmpeg decodes the first audio stream of any file FFmpeg reads, as 32-bit float PCM.
func readFFmpeg(ctx context.Context, path, ffmpeg string) (Samples, error) {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	file, err := os.CreateTemp("", "bandscribe-decode-*.wav")
	if err != nil {
		return Samples{}, err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return Samples{}, err
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-y",
		"-i", path, "-map", "0:a:0", "-c:a", "pcm_f32le", file.Name())
	hideDecoderWindow(cmd)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return Samples{}, ctx.Err()
	}
	if err != nil {
		return Samples{}, fmt.Errorf("FFmpeg: %w %s", err, strings.TrimSpace(string(output)))
	}
	return ReadWAV(file.Name())
}
