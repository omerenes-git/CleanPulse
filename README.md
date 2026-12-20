# CleanPulse

Lightweight, safety-first Windows 11 PC cleaner, disk analyzer, duplicate & similar photo finder, software updater, and privacy utility — compiled as a single portable executable in **pure Go (`CGO_ENABLED=0`) + native Microsoft Edge WebView2**. Zero telemetry, zero ads, zero `node_modules`.

> Türkçe dokümantasyon için: [README.tr.md](README.tr.md) | Architecture & research notes: [RESEARCH.md](RESEARCH.md) | Security policy: [SECURITY.md](SECURITY.md)

![CleanPulse Screenshot](docs/screenshot.png)

## Key Features (v2.1.0)

- **Bilingual UI (TR / EN):** Instant live Turkish/English language switcher in the top bar and Settings dropdown, persisted in `config.json`.

- **Health Check:** Single-scan score across storage, browser privacy, startup impact, registry orphans, and `winget` updates (respecting pinned/ignored apps).
- **Custom Cleaner (3 Tabs):**
  - *Caches & Files:* Windows temp/WER/dumps/Delivery Optimization, Chromium & Firefox browsers, GPU/shader caches, desktop apps, developer package caches, and custom folders — with file-list inspection drawer, reveal in Explorer, and one-click exclude.
  - *SQLite Database Vacuuming:* Shrinks fragmented browser SQLite databases (`PRAGMA quick_check` + `.cpbak` backup + `VACUUM`) without deleting passwords, bookmarks, or cookies.
  - *Community Rules (`Winapp2.ini`):* Optional parser for `MoscaDotTo/Winapp2` with strict safety firewall (`RegKey` ignored, `ExcludeKey` enforced during both scan and delete, system/password paths rejected, opt-in only).
- **Disk Analyzer:** Fast parallel Win32 `FindFirstFileExW` traversal (`FindExInfoBasic` + `LARGE_FETCH` + long-path `\\?\` support), responsive Canvas **Squarified Treemap**, 180+ day old files, developer folder finder (`node_modules`, `.venv`, `target`, `dist`), and **Snapshot Diff** to compare folder growth over time.
- **Duplicates & Similar Photos:**
  - *Exact Duplicates:* 3-stage **BLAKE3** pipeline (size → 4 KB head/tail → full hash).
  - *Similar Photos:* 64-bit perceptual **dHash** clustering with JPEG thumbnail grid (`/api/image-thumb` restricted to scan allowlist), best-quality detection, and keep-at-least-1 safeguard.
- **Conservative Registry Cleaner:** Only flags missing local executable/DLL targets; exports a mandatory UTF-16LE `.reg` backup to `%LOCALAPPDATA%\CleanPulse\backups\` before deleting anything.
- **Startup & Performance:** Non-destructive `StartupApproved` manager, Windows 11 **EcoQoS** (Efficiency Mode) process throttling, working-set RAM trim, smart threshold watcher, browser-close cache clean, and Task Scheduler (`--auto-clean`).
- **Software & Drivers:** Official `winget` single & batch updater, ignore/pin list, `QuietUninstallString` support, deep leftover scan (folders + shortcuts + `HKCU\Software`), driver inventory, and Windows Update driver check (no third-party driver downloaders).
- **Privacy & Tweaks:** 8 reversible Windows 11 privacy/suggestion/performance registry tweaks + strict-allowlist optional Microsoft Store (`Appx`) remover.
- **Maintenance & Shredder:** 1/3-pass file shredder (with honest SSD TRIM caveat), empty folders, broken `.lnk` shortcuts, `Flush DNS`, `DISM /StartComponentCleanup`, `SFC /verifyonly`, System Restore Points, and hardware info.

## Download & Run

Download the latest portable `CleanPulse.exe` and `SHA256SUMS.txt` from [GitHub Releases](https://github.com/omerenes-git/CleanPulse/releases).

- **Standard mode:** Double-click `CleanPulse.exe` to clean user caches, browsers, duplicates, and photos.
- **Administrator mode:** Right-click → *Run as administrator* (or use the in-app button) for `C:\Windows\Temp`, Delivery Optimization, `DISM`, `SFC`, and `HKLM` tweaks/startup items.

### CLI Flags

```powershell
.\CleanPulse.exe                 # Desktop GUI
.\CleanPulse.exe --minimized     # Start hidden in system tray
.\CleanPulse.exe --auto-clean    # Headless safe cleanup (for Task Scheduler)
.\CleanPulse.exe --server --port 18494  # Local HTTP/SSE server mode
```

## Build from Source

Requires Go 1.26+ on Windows (no GCC/CGO, no Node.js required):

```powershell
go vet ./...
go test -count=1 ./...
$env:CGO_ENABLED="0"
go build -ldflags="-H windowsgui -s -w" -o CleanPulse.exe ./cmd/cleanpulse
```

Ready-to-enable GitHub Actions templates for CI and tagged Releases are included in [`docs/github-workflows/`](docs/github-workflows/).

## License

Released under the [MIT License](LICENSE).
