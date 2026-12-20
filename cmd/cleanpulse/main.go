package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"cleanpulse"
	"cleanpulse/internal/cleaner"
	"cleanpulse/internal/config"
	"cleanpulse/internal/server"
	"cleanpulse/internal/winapi"

	"fyne.io/systray"
	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const appTitle = "CleanPulse"

func main() {
	autoClean := flag.Bool("auto-clean", false, "Güvenli kuralları başsız çalıştır ve çık")
	serverOnly := flag.Bool("server", false, "Sadece yerel HTTP sunucusunu başlat (test/geliştirme)")
	port := flag.Int("port", 0, "Sunucu portu (0 = otomatik)")
	minimized := flag.Bool("minimized", false, "Sistem tepsisinde küçültülmüş başlat")
	elevated := flag.Bool("elevated", false, "Yönetici yükseltmesi sonrası eski örneğin kapanmasını bekle")
	flag.Parse()

	cfgStore, err := config.NewStore()
	if err != nil {
		os.Exit(1)
	}
	exePath, _ := os.Executable()
	appDir := filepath.Dir(exePath)

	// 1. Headless scheduled auto-clean mode
	if *autoClean {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		cfg := cfgStore.Get()
		eng := cleaner.NewEngine(appDir, cfgStore.DataDir())
		scanRes, err := eng.Scan(ctx, cfg, nil)
		if err != nil {
			os.Exit(1)
		}
		ids := cleaner.SafeRuleIDs(scanRes.Rules)
		if len(ids) > 0 {
			res, err := eng.Clean(ctx, ids, cfg.DeleteMode, cfg.ShredPasses, cfg, nil)
			if err == nil {
				_ = cfgStore.AddHistory(config.HistoryEntry{
					Type:         "Otomatik Temizlik",
					FilesRemoved: res.FilesRemoved,
					BytesFreed:   res.BytesFreed,
					ItemsSkipped: res.ItemsSkipped,
					DurationMs:   res.DurationMs,
					Summary:      fmt.Sprintf("Zamanlanmış temizlik (%d kural)", len(ids)),
				})
			}
		}
		return
	}

	uiSub, err := fs.Sub(cleanpulse.UIFS, "ui")
	if err != nil {
		os.Exit(1)
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	// 2. Headless server mode for smoke tests / browser verification
	if *serverOnly {
		srv := server.NewServer(uiSub, appDir, cfgStore, nil)
		url, err := srv.Start(rootCtx, *port)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sunucu başlatılamadı: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("READY %s TOKEN=%s\n", url, srv.Token())

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(shutCtx)
		shutCancel()
		return
	}

	// 3. Single-instance guard for GUI mode
	var mutex windows.Handle
	var alreadyRunning bool
	attempts := 1
	if *elevated {
		attempts = 25
	}
	for i := 0; i < attempts; i++ {
		mutex, alreadyRunning = winapi.AcquireSingleInstance(`Local\CleanPulse_SingleInstance`)
		if !alreadyRunning {
			break
		}
		if mutex != 0 {
			_ = windows.CloseHandle(mutex)
			mutex = 0
		}
		if !*elevated || i == attempts-1 {
			if hwnd := winapi.FindWindowByTitle(appTitle); hwnd != 0 {
				winapi.ShowAndFocusWindow(hwnd)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	var mutexOnce sync.Once
	closeMutex := func() {
		mutexOnce.Do(func() {
			if mutex != 0 {
				_ = windows.CloseHandle(mutex)
				mutex = 0
			}
		})
	}
	defer closeMutex()

	var w webview2.WebView
	applyTheme := func(theme string) {
		if w == nil {
			return
		}
		w.Dispatch(func() {
			hwnd := uintptr(w.Window())
			if theme == "light" {
				winapi.SetWindowTheme(hwnd, false, 0x00F8F5F3) // #F3F5F8 in BGR
			} else {
				winapi.SetWindowTheme(hwnd, true, 0x001B1613) // #13161B in BGR
			}
		})
	}

	srv := server.NewServer(uiSub, appDir, cfgStore, applyTheme)
	baseURL, err := srv.Start(rootCtx, *port)
	if err != nil {
		os.Exit(1)
	}

	w = webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  cfgStore.WebViewDataDir(),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  appTitle,
			Width:  1280,
			Height: 820,
			Center: true,
		},
	})
	if w == nil {
		os.Exit(1)
	}
	defer w.Destroy()

	srv.SetQuitFunc(func() {
		rootCancel()
		systray.Quit()
		closeMutex()
		w.Dispatch(func() { w.Terminate() })
	})

	hwnd := uintptr(w.Window())
	winapi.SetWindowIcon(hwnd, cleanpulse.IconICO)
	if cfgStore.Get().Theme == "light" {
		winapi.SetWindowTheme(hwnd, false, 0x00F8F5F3)
	} else {
		winapi.SetWindowTheme(hwnd, true, 0x001B1613)
	}

	// Hook WM_CLOSE to hide to tray if MinimizeToTray is enabled
	winapi.HookCloseToHide(hwnd, func() bool {
		return cfgStore.Get().MinimizeToTray
	}, func() {
		winapi.HideWindow(hwnd)
	})

	if *minimized {
		winapi.HideWindow(hwnd)
	}

	// Launch system tray on its own locked OS thread
	go func() {
		runtime.LockOSThread()
		systray.Run(func() {
			systray.SetIcon(cleanpulse.IconICO)
			systray.SetTitle("CleanPulse")
			systray.SetTooltip("CleanPulse — Sistem Temizleme ve Bakım")

			mOpen := systray.AddMenuItem("CleanPulse'ı Aç", "Uygulama penceresini göster")
			mHealth := systray.AddMenuItem("Hızlı Sağlık Taraması", "Sağlık Kontrolü ekranını aç")
			systray.AddSeparator()
			mQuit := systray.AddMenuItem("Çıkış", "CleanPulse'tan tamamen çık")

			systray.SetOnTapped(func() {
				w.Dispatch(func() { winapi.ShowAndFocusWindow(hwnd) })
			})

			go func() {
				for {
					select {
					case <-rootCtx.Done():
						return
					case <-mOpen.ClickedCh:
						w.Dispatch(func() { winapi.ShowAndFocusWindow(hwnd) })
					case <-mHealth.ClickedCh:
						w.Dispatch(func() {
							winapi.ShowAndFocusWindow(hwnd)
							srv.Hub().Emit("navigate", map[string]string{"view": "health", "action": "scan"})
						})
					case <-mQuit.ClickedCh:
						rootCancel()
						systray.Quit()
						w.Dispatch(func() { w.Terminate() })
						return
					}
				}
			}()
		}, func() {})
	}()

	w.Navigate(baseURL + "/")
	w.Run()

	rootCancel()
	systray.Quit()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = srv.Shutdown(shutCtx)
	shutCancel()
}
