"""Локальный сервер распознавания речи для Attrition (голосовые комментарии, F8).

Отвечает так же, как whisper.cpp server: POST /inference (multipart: file, language, ...) -> {"text": "..."}.
Работает на faster-whisper из уже установленного окружения (см. Attrition_Whisper.bat), модель берётся из кэша
Hugging Face, ничего не копируется и не скачивается заново.
"""
import email
import email.policy
import io
import json
import os
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

MODEL = os.environ.get("WHISPER_MODEL", "large-v3-turbo")
PORT = int(os.environ.get("WHISPER_PORT", "8080"))
LOCK = threading.Lock()


def add_cuda_dll_dirs():
    """pip-пакеты nvidia-* кладут DLL в site-packages/nvidia/*/bin; ctranslate2 ищет их через PATH."""
    if os.name != "nt":
        return
    root = os.path.join(sys.prefix, "Lib", "site-packages", "nvidia")
    if not os.path.isdir(root):
        return
    for sub in sorted(os.listdir(root)):
        for leaf in ("bin", os.path.join("lib", "x64")):
            d = os.path.join(root, sub, leaf)
            if os.path.isdir(d):
                os.environ["PATH"] = d + os.pathsep + os.environ.get("PATH", "")
                try:
                    os.add_dll_directory(d)
                except OSError:
                    pass


def load_model():
    add_cuda_dll_dirs()
    import ctranslate2
    from faster_whisper import WhisperModel

    device = "cuda" if ctranslate2.get_cuda_device_count() > 0 else "cpu"
    ctype = "float16" if device == "cuda" else "int8"

    def load(dev, ct):
        try:
            return WhisperModel(MODEL, device=dev, compute_type=ct, local_files_only=True)
        except Exception as exc:
            print("офлайн-загрузка не удалась (%s), пробую через сеть" % exc, flush=True)
            return WhisperModel(MODEL, device=dev, compute_type=ct)

    print("Загружаю модель %s (%s, %s)..." % (MODEL, device, ctype), flush=True)
    try:
        return load(device, ctype)
    except Exception as exc:
        if device != "cuda":
            raise
        print("CUDA не поднялась (%s), перехожу на процессор" % exc, flush=True)
        return load("cpu", "int8")


def parse_multipart(content_type, body):
    msg = email.message_from_bytes(b"Content-Type: " + content_type.encode() + b"\r\n\r\n" + body,
                                   policy=email.policy.HTTP)
    fields = {}
    for part in msg.iter_parts():
        name = part.get_param("name", header="content-disposition")
        if name:
            fields[name] = part.get_payload(decode=True)
    return fields


class Handler(BaseHTTPRequestHandler):
    model = None

    def reply(self, code, obj):
        b = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        self.reply(200, {"status": "ok", "model": MODEL})

    def do_POST(self):
        if self.path.split("?")[0] != "/inference":
            return self.reply(404, {"error": "not found"})
        try:
            n = int(self.headers.get("Content-Length", "0"))
            if n <= 0 or n > 32 << 20:
                return self.reply(400, {"error": "bad length"})
            fields = parse_multipart(self.headers.get("Content-Type", ""), self.rfile.read(n))
            wav = fields.get("file")
            if not wav:
                return self.reply(400, {"error": "no file"})
            lang = (fields.get("language") or b"").decode().strip() or None
            if lang == "auto":
                lang = None
            with LOCK:
                segs, _ = self.model.transcribe(io.BytesIO(wav), language=lang, beam_size=5,
                                                temperature=0.0, vad_filter=True)
                text = " ".join(s.text.strip() for s in segs).strip()
            self.reply(200, {"text": text})
        except Exception as exc:
            print("ошибка:", exc, flush=True)
            self.reply(500, {"error": str(exc)})

    def log_message(self, fmt, *args):
        pass


def main():
    Handler.model = load_model()
    srv = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
    print("Whisper-сервер готов: http://127.0.0.1:%d/inference" % PORT, flush=True)
    srv.serve_forever()


if __name__ == "__main__":
    main()
