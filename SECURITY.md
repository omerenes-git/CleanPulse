# Security Policy / Güvenlik Politikası

CleanPulse is designed with conservative, transparent, and local-first security defaults.

## Built-in Safety Architecture

- **Recycle Bin by default:** File and duplicate deletions default to the Windows Recycle Bin (`SHFileOperationW`).
- **Protected system & user paths:** Drive roots, `C:\Windows\System32`, `SysWOW64`, `WinSxS`, `Boot`, `Program Files`, `Program Files (x86)`, `Recovery`, user profile roots, and CleanPulse's own binary/data directories cannot be deleted by cleaner rules or user tools.
- **No browser credentials touched:** Passwords (`Login Data`, `logins.json`), bookmarks (`Bookmarks`, `places.sqlite` deletion), and autofill databases are never targeted.
- **24-hour recent-file guard:** Temporary and log rules skip files modified within the last 24 hours by default.
- **Winapp2.ini firewall:** Community rules are opt-in (unchecked by default), all `RegKey*` directives are ignored, `ExcludeKey*` entries are strictly enforced during both scan and delete, and sensitive/system paths are rejected.
- **Mandatory Registry backups:** Cleaning any registry entry first exports a merged UTF-16LE `.reg` backup to `%LOCALAPPDATA%\CleanPulse\backups\`; any key whose backup fails is skipped.
- **SQLite integrity & rollback:** `VACUUM` runs only after `PRAGMA quick_check` passes and a `.cpbak` copy is created; failures automatically restore the original file.
- **Local API isolation:** The embedded HTTP/SSE server binds strictly to `127.0.0.1`, requires a per-session CSPRNG token (`X-App-Token` / `subtle.ConstantTimeCompare`), checks `Origin`, and restricts `/api/image-thumb` exclusively to paths returned by the latest Similar Photos scan.
- **No telemetry & no third-party driver downloaders:** All settings, logs, snapshots, and backups remain locally in `%LOCALAPPDATA%\CleanPulse\`.
- **Safe Appx allowlist:** Optional Microsoft Store app removal strictly blocks core apps (Store, Winget, Security, Photos, Terminal, Calculator, Notepad).

## Unsigned Binaries & SmartScreen

Release binaries built without a paid EV code-signing certificate may trigger a Windows SmartScreen "Unknown publisher" warning. You can verify the download against `SHA256SUMS.txt` on the Releases page or build directly from source with:

```powershell
$env:CGO_ENABLED="0"
go build -ldflags="-H windowsgui -s -w" -o CleanPulse.exe ./cmd/cleanpulse
```

## Reporting a Vulnerability

Please report security issues privately via **GitHub Security Advisories** or open an issue on this repository without sharing sensitive personal data.
