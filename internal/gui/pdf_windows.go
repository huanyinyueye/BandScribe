package gui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const maxPDFBytes = 64 << 20
const maxRecognizedScoreBytes = 16 << 20
const pdfUploadTimeout = 30 * time.Second

func audiverisPath() string {
	for _, variable := range []string{"ProgramW6432", "ProgramFiles"} {
		folder := os.Getenv(variable)
		if !filepath.IsAbs(folder) {
			continue
		}
		path := filepath.Join(folder, "Audiveris", "Audiveris.exe")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

func (server *Server) pdfSupport(*http.Request) (any, error) {
	return object{"available": audiverisPath() != ""}, nil
}

func (server *Server) recognizePDF(w http.ResponseWriter, r *http.Request) {
	path := audiverisPath()
	if path == "" {
		writeError(w, apiError(http.StatusServiceUnavailable, "請先將 Audiveris 安裝在預設位置。"))
		return
	}
	select {
	case server.recognizing <- struct{}{}:
		defer func() { <-server.recognizing }()
	default:
		writeError(w, apiError(http.StatusConflict, "另一份 PDF 正在辨識，請稍後再試。"))
		return
	}
	dir, err := os.MkdirTemp("", "bandscribe-omr-*")
	if err != nil {
		writeError(w, err)
		return
	}
	defer os.RemoveAll(dir)
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Now().Add(pdfUploadTimeout)); err != nil {
		writeError(w, err)
		return
	}
	input := filepath.Join(dir, "score.pdf")
	err = stagePDF(input, http.MaxBytesReader(w, r.Body, maxPDFBytes))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := controller.SetReadDeadline(time.Time{}); err != nil {
		writeError(w, err)
		return
	}
	data, extension, err := runPDFRecognition(r.Context(), path, dir, input)
	if err != nil {
		if r.Context().Err() == nil {
			writeError(w, err)
		}
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Score-Extension", extension)
	_, _ = w.Write(data)
}

func stagePDF(input string, source io.Reader) error {
	file, err := os.Create(input)
	if err != nil {
		return err
	}
	var header [5]byte
	_, err = io.ReadFull(source, header[:])
	if errors.Is(err, os.ErrDeadlineExceeded) {
		_ = file.Close()
		return apiError(http.StatusRequestTimeout, "PDF 上傳超時，請重新選擇檔案。")
	}
	if err != nil || !bytes.Equal(header[:], []byte("%PDF-")) {
		_ = file.Close()
		return apiError(http.StatusBadRequest, "這個檔案不是有效的 PDF。")
	}
	_, err = io.Copy(file, io.MultiReader(bytes.NewReader(header[:]), source))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	var sizeError *http.MaxBytesError
	if errors.As(err, &sizeError) {
		return apiError(http.StatusRequestEntityTooLarge, "PDF 上限為 64 MiB。")
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return apiError(http.StatusRequestTimeout, "PDF 上傳超時，請重新選擇檔案。")
	}
	return err
}

func runPDFRecognition(ctx context.Context, executable, dir, input string) ([]byte, string, error) {
	output := filepath.Join(dir, "output")
	if err := os.Mkdir(output, 0o700); err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "-batch", "-transcribe", "-export", "-output", output, "--", input)
	command.Dir = filepath.Dir(executable)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := command.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, "", apiError(http.StatusGatewayTimeout, "PDF 辨識超時。請拆成較短的 PDF 再試。")
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		log.Printf("PDF recognition: %v", err)
		return nil, "", apiError(http.StatusUnprocessableEntity, "Audiveris 無法辨識這份 PDF。請確認頁面清楚、沒有密碼，並以標準五線譜為主。")
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		return nil, "", err
	}
	var score string
	for _, entry := range entries {
		extension := strings.ToLower(filepath.Ext(entry.Name()))
		if entry.Type().IsRegular() && (extension == ".mxl" || extension == ".musicxml") {
			if score != "" {
				return nil, "", apiError(http.StatusUnprocessableEntity, "這份 PDF 包含多首曲目。請拆開辨識，或用 Audiveris 匯出後逐首匯入。")
			}
			score = entry.Name()
		}
	}
	if score == "" {
		return nil, "", apiError(http.StatusUnprocessableEntity, "Audiveris 未找到可匯出的樂譜。請試用更清晰的五線譜。")
	}
	result, err := os.Open(filepath.Join(output, score))
	if err != nil {
		return nil, "", err
	}
	defer result.Close()
	data, err := io.ReadAll(io.LimitReader(result, maxRecognizedScoreBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxRecognizedScoreBytes {
		return nil, "", apiError(http.StatusUnprocessableEntity, "辨識結果過大，請把 PDF 拆成較短的檔案。")
	}
	return data, strings.ToLower(filepath.Ext(score)), nil
}
