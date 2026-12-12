@echo off
chcp 65001 >nul
rem Запуск уже собранного приложения. Если файла нет — сначала build.cmd.
cd /d "%~dp0"
if not exist "build\bin\Avitoparser.exe" (
  echo Сначала соберите приложение: build.cmd
  pause
  exit /b 1
)
start "" "build\bin\Avitoparser.exe"
