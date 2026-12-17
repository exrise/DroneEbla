@echo off
chcp 65001 >nul
rem Attrition + сервер распознавания речи для голосовых комментариев (F8).
rem Сервер (whisper_server.py) работает на faster-whisper из уже установленного окружения WP,
rem модель large-v3-turbo берётся из кэша Hugging Face. Ничего не копируется.
rem Сервер запускается свернутым и закрывается вместе с игрой.

set "PYTHON=E:\Docs\Py\Задачи\WP\.venv\Scripts\python.exe"
set "WHISPER_PORT=8080"

if not exist "%PYTHON%" (
  echo Не найден Python окружения Whisper: %PYTHON%
  echo Игра запустится без распознавания речи: записи будут сохраняться, но без текста.
  goto game
)

start "Whisper server" /min "%PYTHON%" "%~dp0whisper_server.py"
rem Модель грузится несколько секунд; игра ждать её не обязана.

:game
cd /d "%~dp0"
start "" /wait "%~dp0Attrition.exe"

rem Закрыть сервер, запущенный этим батником.
taskkill /f /t /fi "WINDOWTITLE eq Whisper server*" >nul 2>&1
