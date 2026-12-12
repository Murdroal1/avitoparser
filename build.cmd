@echo off
chcp 65001 >nul
rem Сборка приложения. Wails собирает только через build-теги,
rem поэтому "go build" тут не подходит: получится exe, который
rem при запуске просит правильные build-теги.
cd /d "%~dp0"
call wails build -nsis -webview2 download
if errorlevel 1 (
  echo.
  echo Сборка не удалась.
  pause
  exit /b 1
)
rem wails build очищает frontend\dist — возвращаем заглушку,
rem чтобы папка оставалась в репозитории.
if not exist "frontend\dist\.gitkeep" type nul > "frontend\dist\.gitkeep"
echo.
echo Готово: build\bin\Avitoparser.exe и build\bin\Avitoparser-setup.exe
pause
