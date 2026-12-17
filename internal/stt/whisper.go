// Package stt отправляет запись речи на локальный сервер whisper.cpp и возвращает текст.
package stt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Transcribe распознаёт WAV (16 кГц, моно, 16 бит) на сервере whisper.cpp (url — адрес без пути, например
// http://127.0.0.1:8080). lang — язык речи (пусто — определить самому).
func Transcribe(ctx context.Context, url, lang string, wav []byte) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "note.wav")
	if err != nil {
		return "", err
	}
	fw.Write(wav)
	mw.WriteField("response_format", "json")
	mw.WriteField("temperature", "0.0")
	if lang != "" {
		mw.WriteField("language", lang)
	}
	mw.Close()

	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(url, "/")+"/inference", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("сервер Whisper ответил %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		Text  string `json:"text"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", fmt.Errorf("непонятный ответ Whisper: %w", err)
	}
	if out.Error != "" {
		return "", fmt.Errorf("Whisper: %s", out.Error)
	}
	return strings.Join(strings.Fields(out.Text), " "), nil
}
