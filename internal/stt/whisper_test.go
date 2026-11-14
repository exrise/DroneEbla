package stt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranscribe(t *testing.T) {
	var gotLang, gotFile string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inference" {
			http.NotFound(w, r)
			return
		}
		r.ParseMultipartForm(1 << 20)
		gotLang = r.FormValue("language")
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		b := make([]byte, 16)
		n, _ := f.Read(b)
		gotFile = string(b[:n])
		w.Write([]byte(`{"text": "  склад   не  горит \n"}`))
	}))
	defer srv.Close()
	text, err := Transcribe(context.Background(), srv.URL+"/", "ru", []byte("RIFFxxxx"))
	if err != nil {
		t.Fatal(err)
	}
	if text != "склад не горит" || gotLang != "ru" || !strings.HasPrefix(gotFile, "RIFF") {
		t.Fatalf("текст %q, язык %q, файл %q", text, gotLang, gotFile)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "модель не загружена", 500)
	}))
	defer bad.Close()
	if _, err := Transcribe(context.Background(), bad.URL, "ru", []byte("x")); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("ошибка сервера должна возвращаться: %v", err)
	}
}
