package main

import (
	"context"
	_ "embed"
	"log"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/energye/systray"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Нативный MessageBox нужен, потому что Wails v2 на Windows умеет
// показывать только «Да/Нет», а нам нужны три варианта: закрыть,
// свернуть в трей или отмена.
var (
	user32         = syscall.NewLazyDLL("user32.dll")
	procMessageBox = user32.NewProc("MessageBoxW")
)

const (
	mbYesNoCancel   = 0x00000003
	mbIconQuestion  = 0x00000020
	mbDefButton2    = 0x00000100
	mbSetForeground = 0x00010000
	mbTopmost       = 0x00040000
	idYes           = 6
	idNo            = 7
	idCancel        = 2
)

// askCloseAction показывает вопрос с тремя кнопками и возвращает выбор.
func askCloseAction(title, text string) int {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	flags := uintptr(mbYesNoCancel | mbIconQuestion | mbDefButton2 | mbSetForeground | mbTopmost)
	ret, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return int(ret)
}

// trayIcon — иконка в области уведомлений Windows. Берём тот же .ico,
// что Wails встраивает в приложение, чтобы вид был единым.
//
//go:embed build/windows/icon.ico
var trayIcon []byte

// runTray поднимает иконку в системном трее. Вызывается в отдельной
// горутине с LockOSThread: скрытое окно трея и его цикл сообщений должны
// жить на одном потоке ОС, иначе клики по меню не доходят.
func (a *App) runTray() {
	runtime.LockOSThread()
	systray.Run(a.trayReady, func() {
		log.Printf("Трей остановлен")
	})
}

// trayReady создаёт меню трея. Выполняется, когда иконка уже добавлена.
func (a *App) trayReady() {
	systray.SetIcon(trayIcon)
	systray.SetTooltip("Avitoparser — поиск выгодных GoPro на Avito")

	mOpen := systray.AddMenuItem("Открыть Avitoparser", "Показать главное окно")
	mScan := systray.AddMenuItem("Запустить скан", "Проверить свежие объявления Avito")
	mFull := systray.AddMenuItem("Полный сбор", "Обойти все ценовые диапазоны Avito")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Выход", "Закрыть приложение полностью")

	mOpen.Click(func() { a.ShowWindow() })
	mScan.Click(func() {
		a.ShowWindow()
		if err := a.svc.StartScan(false); err != nil {
			log.Printf("Скан из трея: %v", err)
		}
	})
	mFull.Click(func() {
		a.ShowWindow()
		if err := a.svc.StartScan(true); err != nil {
			log.Printf("Полный сбор из трея: %v", err)
		}
	})
	mQuit.Click(func() { a.Quit() })

	// Левый клик по иконке открывает окно, правый — показывает меню.
	systray.SetOnClick(func(systray.IMenu) { a.ShowWindow() })
	systray.SetOnDClick(func(systray.IMenu) { a.ShowWindow() })
}

// ShowWindow показывает и поднимает главное окно из трея.
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	log.Printf("Трей: открываю окно")
	wailsruntime.WindowShow(a.ctx)
	wailsruntime.WindowUnminimise(a.ctx)
	wailsruntime.WindowSetAlwaysOnTop(a.ctx, true)
	wailsruntime.WindowSetAlwaysOnTop(a.ctx, false)
	// После долгого сна WebView2 иногда не просыпается вместе с окном.
	// Проверяем окно и, если нужно, показываем его напрямую через WinAPI.
	go a.ensureWindowVisible()
}

// ensureWindowVisible добивается, чтобы окно действительно появилось.
func (a *App) ensureWindowVisible() {
	time.Sleep(400 * time.Millisecond)
	if appWindowVisible() {
		return
	}
	if appShowWindowNative() {
		log.Printf("Трей: окно открыл напрямую через WinAPI")
		return
	}
	time.Sleep(1200 * time.Millisecond)
	if appWindowVisible() {
		return
	}
	// Wails не справился — перезагружаем интерфейс и пробуем ещё раз.
	log.Printf("Трей: окно не открылось, перезагружаю интерфейс")
	wailsruntime.WindowReload(a.ctx)
	time.Sleep(2 * time.Second)
	if appShowWindowNative() {
		log.Printf("Трей: окно открыто после перезагрузки интерфейса")
		return
	}
	log.Printf("Трей: не удалось открыть окно")
}

// watchShowRequests показывает окно, когда пользователь запускает exe ещё
// раз. Это спасает, если иконка трея перестала отвечать после сна Windows.
func (a *App) watchShowRequests() {
	path := showRequestPath()
	if path == "" {
		return
	}
	for {
		time.Sleep(3 * time.Second)
		if _, err := os.Stat(path); err == nil {
			_ = os.Remove(path)
			log.Printf("Повторный запуск приложения: показываю окно")
			a.ShowWindow()
		}
	}
}

// HideToTray прячет окно в трей, не завершая приложение.
func (a *App) HideToTray() {
	if a.ctx == nil {
		return
	}
	wailsruntime.WindowHide(a.ctx)
}

// Quit полностью закрывает приложение (в том числе иконку трея).
func (a *App) Quit() {
	a.setQuitting(true)
	systray.Quit()
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

// beforeClose перехватывает крестик окна и спрашивает, что делать:
// закрыть приложение полностью или свернуть его в трей.
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.isQuitting() {
		return false
	}
	_ = ctx
	choice := askCloseAction("Avitoparser",
		"Закрыть Avitoparser?\n\n"+
			"«Да» — закрыть полностью: приложение выключится, автоскан остановится.\n\n"+
			"«Нет» — свернуть в трей: приложение продолжит работать в фоне и сканировать Avito по расписанию.\n\n"+
			"«Отмена» — оставить окно открытым.")
	switch choice {
	case idYes:
		return false
	case idNo:
		a.HideToTray()
		return true
	default: // «Отмена» или закрытие диалога
		return true
	}
}

func (a *App) setQuitting(v bool) {
	a.quitMu.Lock()
	a.quitting = v
	a.quitMu.Unlock()
}

func (a *App) isQuitting() bool {
	a.quitMu.Lock()
	defer a.quitMu.Unlock()
	return a.quitting
}
