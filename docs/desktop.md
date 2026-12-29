# Shifrus desktop 1.4.8

[English quick start](../README.md) · [Инструкция на русском](../README.ru.md) · [Build and test](#build-from-source) · [Проверка сборки](#проверка-сборки)

This guide covers the `macos` branch at [7e814540de17f12e02058814cf00f2da20495076](https://github.com/jabrailkhalil/shifrus/commit/7e814540de17f12e02058814cf00f2da20495076). The [desktop workflow](../.github/workflows/desktop.yml) builds an Apple silicon and Intel universal app and a Windows x64 executable. The embedded 1.4.8 extension builds are test copies. The submitted 1.4.7 packages remain separate. See [extension privacy](EXTENSION-PRIVACY.md).

## Download and verify

[GitHub Actions run 52635453790](https://github.com/jabrailkhalil/shifrus/actions/runs/52635453790) contains both platform packages. For a browser download, extract the outer Actions archive once. The SHA-256 values below cover the **inner ZIP files**. GitHub CLI extracts the outer archive for you. Run the command for your platform in an empty directory.

| ZIP file | SHA-256 |
| --- | --- |
| `Shifrus-macos-universal.zip` | `afb140cfca6ecda2b4284814f7f9a8ab1e6b0d7c61748d6d901143813886d267` |
| `Shifrus-windows-x64.zip` | `84b61a9a339284a2fcef0e2d7d6a54a9cdb50e578143a5e53b50b88b0e706154` |

### macOS

```bash
gh run download 52635453790 --repo jabrailkhalil/shifrus --name Shifrus-macos-universal
shasum -a 256 Shifrus-macos-universal.zip
```

Compare the digest before extracting. Move **Shifrus.app** to **Applications** in Finder. Use the complete bundle with its original name. The tracker filter's authorization helper checks the bundle path. Login registration rejects temporary, translocated and mounted-volume paths.

```bash
codesign --verify --strict /Applications/Shifrus.app
lipo /Applications/Shifrus.app/Contents/MacOS/shifrus -verify_arch arm64 x86_64
open /Applications/Shifrus.app
```

The build declares macOS 12.0 as its deployment target. The native panel uses AppKit and WKWebView. The ad hoc signature checks local bundle integrity. It provides no Apple Developer ID or notarization. If macOS blocks launch, review the source and build locally. An organization may also restrict apps or login items.

### Windows x64

```powershell
gh run download 52635453790 --repo jabrailkhalil/shifrus --name Shifrus-windows-x64
Get-FileHash -Algorithm SHA256 .\Shifrus-windows-x64.zip
```

Check the digest. From a permanent local folder, extract into a fresh directory and start the EXE.

```powershell
Expand-Archive -LiteralPath .\Shifrus-windows-x64.zip -DestinationPath .\Shifrus
Start-Process -FilePath .\Shifrus\Shifrus.exe
```

The native panel uses Microsoft Edge WebView2 Runtime. Normal startup can fall back to a browser. The EXE lacks an Authenticode signature. Review any system warning before proceeding. The hashes above identify this particular Actions build. A fresh source build or a different release can produce different bytes.

## Permissions and changes

Start Shifrus as your normal user. Open **Settings** to choose individual controls before enabling the shield. The local panel uses a loopback address on `127.0.0.1` with a dynamically assigned port.

| Operation | macOS | Windows |
| --- | --- | --- |
| Change the system tracker filter | macOS may request administrator credentials for Shifrus's block in `/private/etc/hosts`. | UAC may request approval to change the Windows system hosts file. |
| Restore account preferences | Recorded under `~/Library/Application Support/shifrus/privacy-undo.json`. Finder and Dock may refresh at the next login. | Recorded under `%LOCALAPPDATA%\Shifrus\privacy-undo.json`. Windows policies can limit the available settings. |
| Start at login | Explicit opt-in writes `~/Library/LaunchAgents/app.shifrus.login.plist`. Check Login Items if launch is blocked. | First normal launch from a stable location attempts to add the current user's `Shifrus` Run entry. OS startup controls still apply. |
| Connect Firefox | Per-user manifest at `~/Library/Application Support/Mozilla/NativeMessagingHosts/dev.clickn.shifrus.json`. | Per-user registration in `HKCU\Software\Mozilla\NativeMessagingHosts\dev.clickn.shifrus`. |
| Inspect permissions | Opens the relevant System Settings pane. Grant or revoke access there. | Shows Windows settings and available activity records. The record can be incomplete. |

The filter affects programs using system name resolution across the machine. A domain already listed outside the Shifrus block is protected from editing in the panel. **Domains and exceptions** searches a local list of 149 exact names. A URL is reduced to its hostname. Searching does not contact the site or create a new rule. macOS checks the recorded entries. Windows can also inspect local resolution results. Separate DNS, open connections and direct IP traffic can escape filtering.

On macOS, browser detection looks in `/Applications` and `~/Applications`. Use **Connect Firefox** in the [quick start](../README.md#connect-firefox) to set up a regular profile. Check the browser's own acknowledgement in the panel. Chrome and Edge keep their independent extension controls. Desktop updates leave manually loaded extension copies in place.

## Panel access

An app window exchanges a single-use invitation within 60 seconds. The credential stays in memory. Refreshing a browser tab cannot repeat the exchange. Reopen the panel from the app. A disconnected panel hides stale protection results. The local reopen key only activates the window.

For unattended tools, set `SHIFRUS_API_TOKEN` to 32 random bytes encoded as 64 hex characters in the child process environment before passing `--no-ui`. Use the `X-App-Token` header and keep it out of URLs and logs. A missing or malformed key prevents startup. The interactive app generates its own credential.

## Reopen, quit and remove

- Click the icon to return to the panel. Right-click it, or Control-click on Mac, for the last local status and the quit command. A separate status covers **shield off with the tracker filter active**. The browser reports its own state.
- Closing the native panel with a working menu bar or tray icon leaves the controller running. To launch hidden, use `open /Applications/Shifrus.app --args --tray` or `.\Shifrus.exe --tray` from the directory containing the EXE. An existing instance can reopen its panel instead.
- **Keep until exit** keeps the tracker filter running when the shield is switched off. To restore all recorded changes, choose **Quit Shifrus** or **Exit**. Check any request to remove the filter. If a change cannot be restored, keep Shifrus open, inspect **ⓘ** and retry. A forced exit can leave settings applied.
- Before moving or removing the app, turn off startup and disconnect Firefox. Quit normally and confirm restoration before deleting the bundle or EXE. Preserve the undo record while troubleshooting. Replace the bundle manually for Mac updates. Windows supports an explicit check for signed release packages.

## Build from source

Use GitHub CLI in a new directory. If Actions artifacts expire, the commit still identifies the source used for this build.

```sh
gh repo clone jabrailkhalil/shifrus Shifrus-src -- --branch macos
cd Shifrus-src
git switch --detach 7e814540de17f12e02058814cf00f2da20495076
```

Run the remaining build commands from the repository root. The Go module declares 1.25.0. The workflow uses Go 1.26.x with vendored dependencies and Node.js 24 for JavaScript tests. The Mac build also needs Xcode Command Line Tools with the macOS SDK, clang, lipo and codesign.

### Build on a Mac

```bash
go test -mod=vendor -count=1 ./...
bash build.sh --mac-only
codesign --verify --strict dist/Shifrus.app
lipo dist/Shifrus.app/Contents/MacOS/shifrus -verify_arch arm64 x86_64
```

The script uses cgo for each architecture, joins the executables and writes `dist/Shifrus.app` and `dist/Shifrus-macos-universal.zip`. For a normal launch, move the app to Applications first.

### Build on Windows x64

```powershell
go test -mod=vendor -count=1 ./...
go build -mod=vendor -trimpath -ldflags "-s -w -X main.appVersion=1.4.8 -H=windowsgui" -o dist/Shifrus.exe ./desktop
Compress-Archive -LiteralPath .\dist\Shifrus.exe -DestinationPath .\dist\Shifrus-windows-x64.zip
```

Run the JavaScript checks from the same directory on either platform.

```sh
node --test desktop/domain_search.test.mjs desktop/firefox_status.test.mjs desktop/panel_session.test.mjs desktop/region_mode.test.mjs extension/tools/popup.test.mjs extension/tools/extension.test.mjs extension/tools/privacy.test.mjs extension/tools/filter-status.test.mjs extension/tools/worker-consent.test.mjs
```

## Verify the native panel

Quit any existing Shifrus instance first. Run in a logged-in graphical session. Use a fresh working directory for each attempt. The `--smoke` check opens the real panel and exercises navigation without pressing the shield or connecting a Firefox profile.

### Mac panel

```bash
bin="$PWD/dist/Shifrus.app/Contents/MacOS/shifrus"
out="$(mktemp -d)"
(cd "$out" && "$bin" --smoke)
ls -l "$out"/*.png
```

For the installed build, set `bin=/Applications/Shifrus.app/Contents/MacOS/shifrus`. A successful run saves six WKWebView screenshots covering the shield, settings, filter, domain search, pairing page and expanded details.

### Windows panel

This check requires the system WebView2 Runtime under Program Files. Remove WebView2 launch overrides from the test environment. The following PowerShell sample gives the child process separate temporary paths. Its output stays under `$panel`.

```powershell
$root = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
$panel = (New-Item -ItemType Directory -Path "$root\panel").FullName
$start = [Diagnostics.ProcessStartInfo]::new()
$start.FileName = (Resolve-Path .\dist\Shifrus.exe).Path
$start.WorkingDirectory = $panel
$start.Arguments = '--smoke'
$start.UseShellExecute = $false
$start.EnvironmentVariables['RUNNER_TEMP'] = $root
$start.EnvironmentVariables['LOCALAPPDATA'] = (New-Item -ItemType Directory -Path "$panel\Local").FullName
$start.EnvironmentVariables['APPDATA'] = (New-Item -ItemType Directory -Path "$panel\Roaming").FullName
$process = [Diagnostics.Process]::Start($start)
if (!$process.WaitForExit(90000) -or $process.ExitCode -ne 0) { throw 'Panel check failed' }
Get-ChildItem -LiteralPath $panel -Filter '*.png'
```

This checks the home screen and settings, saves two WebView2 screenshots, then checks that the panel restores after minimizing. A browser fallback cannot pass this check.

## Verification scope

All three jobs in [run 52635453790](https://github.com/jabrailkhalil/shifrus/actions/runs/52635453790) passed. The two macOS 15 jobs extracted the universal package into `/Applications` on hosted Apple silicon and Intel runners, verified both slices and the ad hoc signature, and exercised WKWebView. The Windows Server 2025 runner built the ZIP, ran JavaScript tests and exercised the built EXE with WebView2.

The [browser workflow](https://github.com/jabrailkhalil/shifrus/actions/runs/52635453822) exercised the real filtering modules in temporary extensions in Firefox 162 on Linux and Edge 159 on Windows. The harness replaces the worker entry point with a local test page. It verifies live rule readback, detection of a removed rule, cleanup of tab state and absence of IP-service grants. The Node tests separately cover worker and popup interactions with simulated browser APIs.

The automated tests use temporary hosts data and isolated preferences for changes. The Windows workflow opts into a round trip on a temporary copy of hosts. These checks leave live administrator prompts, real sign-in after reboot, a user's Firefox session, managed-device policies, public VPN exits and older OS releases for separate verification. [Earlier Windows test notes](TESTING.md) cover other versions.

## Проверка сборки

Для [сборки 52635453790](https://github.com/jabrailkhalil/shifrus/actions/runs/52635453790) прошли три задания. На Mac с Apple silicon и Intel под macOS 15 архив распаковали в «Программы», проверили подпись и обе архитектуры, открыли шесть экранов WKWebView. На Windows Server 2025 проверили панель WebView2, переход в настройки и возврат после сворачивания.

[Контрольные суммы](#download-and-verify) относятся к внутренним ZIP. Команда `gh run download` сразу выдаёт такой архив. При загрузке из браузера распакуйте внешнюю оболочку GitHub Actions один раз. Для [сборки из исходников](#build-from-source) используйте указанный коммит. Перед [проверкой панели](#verify-the-native-panel) выйдите из уже запущенной копии приложения.

[В Firefox и Edge](https://github.com/jabrailkhalil/shifrus/actions/runs/52635453822) проверили выдачу и удаление правил фильтра, потерю правила, очистку данных вкладки и отсутствие доступа к сервисам региона. Тестовая страница вызывает модули фильтрации без подключения к личному профилю. Обмен сообщениями с фоновым скриптом проверен отдельно на имитации API браузеров.

В тестах изменения применялись к временным данным. Проверка панели не нажимает кнопку щита. Реальный запрос прав администратора, вход после перезагрузки, связь с рабочим профилем Firefox, выход VPN и совместимость со старыми версиями ОС требуют отдельных проверок.
