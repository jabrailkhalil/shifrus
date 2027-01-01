<p align="center">
  <a href="README.md">English</a> &nbsp;·&nbsp; <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <img src="desktop/web/favicon.png" width="64" alt="">
</p>
<h1 align="center">Shifrus</h1>
<p align="center">A privacy switch for Windows and the browser you already use.</p>

<p align="center">
  <strong><a href="https://github.com/jabrailkhalil/shifrus/releases/latest">Download for Windows x64</a></strong> &nbsp;·&nbsp;
  <a href="#quick-start">Quick start</a> &nbsp;·&nbsp;
  <a href="#connect-firefox">Firefox</a> &nbsp;·&nbsp;
  <a href="#chrome-and-edge">Chrome &amp; Edge</a> &nbsp;·&nbsp;
  <a href="#build-and-test">Build</a>
</p>

<p align="center">
  <img src="docs/protection.png" alt="Start screen with the shield button" width="32%">
  <img src="docs/trace.png" alt="Progress follows the shield outline" width="32%">
  <img src="docs/working.png" alt="Protection on with Firefox connected" width="32%">
</p>

Shifrus blocks requests to known tracker domains and limits four Windows personalization settings. Connect Firefox to use the same switch in your regular browser profile. Your existing tabs, saved passwords and sign-ins stay in place.

You can also use the **extension on its own**. Set a time zone for one tab, filter third-party trackers or copy a link without common campaign parameters. No Shifrus account is required.

## Quick start

1. Download the **Windows ZIP** from the [latest release](https://github.com/jabrailkhalil/shifrus/releases/latest). Extract it to a folder you want to keep. Open **Shifrus.exe**.
2. Select the shield. Windows may ask for permission to update its system-wide hosts file.
3. Select **ⓘ** to see which controls were applied and how many domains Windows resolved as expected. **Windows protection** means that Firefox has yet to confirm its own settings.
4. Select the shield again to restore the previous settings. You can turn individual features off in **Settings**. Select the home icon in the same corner to return.

| What you want to do | Where to go |
| --- | --- |
| Keep the filter running with the window closed | Close or minimize the panel. Use the tray icon to reopen it. |
| Stop the app and restore its changes | Right-click the tray icon and choose **Exit**. Allow Windows to remove the filter if prompted. |
| Choose which sites to allow | **Settings → Tracker filter**. Exclude a domain or a whole category. |
| Keep filtering while the shield is off | Select **Keep until exit** in the tracker filter. Exiting still restores the original file entries. |
| Disable automatic launch | Turn off **Start in tray with Windows** in Settings. Automatic launch starts the controller. After an explicit exit the shield remains off until you turn it on again. |

### Background filtering on Windows

Turn on the shield once. The Windows hosts file blocks selected names for all users, including when the panel is closed. No extension, traffic capture, proxy or new Windows service is needed for these rules. The tray checks the block at startup and every two minutes. It can restore a missing block only when the rest of the file still matches the recorded original. It leaves edited blocks and external aliases alone. If Windows needs approval, select **Update filter** on the home screen. The background check never asks for elevation.

New reviewed entries ship with the desktop build. A complete default selection follows additions. A custom subset stays fixed. Legacy profiles with the original 139 domains keep the ten previously absent domains excluded. To review them, open **Settings → Tracker filter → Domains and exceptions**. **Exit** in the tray undoes the active rules.

### What each component does

| Feature | Windows app | Extension only | Firefox + Windows |
| --- | :---: | :---: | :---: |
| Filter known domains for apps using Windows name resolution | ✓ | — | ✓ |
| Apply and undo Windows personalization settings | ✓ | — | ✓ |
| Filter the selected tab and clean links | — | ✓ | ✓ |
| Choose a tab time zone without changing the computer clock | — | ✓ | ✓ |
| Follow the desktop switch for Firefox tracking and cookie controls | — | — | ✓ |
| Compare supported split-routing rules for the current Firefox tab | — | — | ✓ |

## Browser extension 1.5.0

Open **uBlock** to pause a site, manage filter lists or inspect settings. Firefox uses the full uBlock Origin engine. Chrome and Edge use uBlock Origin Lite in Complete mode on new profiles. Filtering starts immediately. The browser may ask you to approve access to all sites. Review the [privacy policy](docs/EXTENSION-PRIVACY.md) and [engine details](extension/engine/README.md). The browser code is distributed under [GPLv3](extension/LICENSE). These independent builds are modified by clickn.dev.

[Manual downloads and source](https://github.com/jabrailkhalil/shifrus/releases/tag/v1.5.0) · [Chrome Web Store](https://chromewebstore.google.com/detail/shifrus/bllofjgnkodcglcldieibopcniglngma) · Store versions may lag behind GitHub during review.

## Connect Firefox

Use your current profile to stay signed in. The helper connects only after you choose **Connect Firefox** in Shifrus.

1. Choose **Open Firefox and copy folder path**. Shifrus opens Firefox’s temporary add-ons page and copies the folder path.
2. In Firefox, select **Load Temporary Add-on**. In the file picker, paste the path into **File name** and press **Enter**.
3. Select **Shifrus.zip** in that folder. Keep the ZIP intact. Return to the app to check the connection.

If the setup page did not open, enter `about:debugging#/runtime/this-firefox` in Firefox. You can also select the **Firefox ZIP** from the [browser release](https://github.com/jabrailkhalil/shifrus/releases/tag/v1.5.0) directly in the file picker.

**After a browser restart** Firefox removes [temporary add-ons](https://extensionworkshop.com/documentation/develop/temporary-installation-in-firefox/). Select the ZIP again to reconnect. Permanent installation requires a [Mozilla-signed package](https://extensionworkshop.com/documentation/publish/signing-and-distribution-overview/). If only Shifrus was restarted, clicking its extension icon can re-establish the connection.

<p align="center">
  <img src="docs/choices.png" alt="Choose protection settings" width="32%">
  <img src="docs/setup-en.png" alt="Connect Firefox from Windows" width="32%">
  <img src="docs/browserHome.png" alt="Choose a browser or a separate profile" width="32%">
</p>

## Chrome and Edge

Download the **Chrome ZIP**, extract it, then open `chrome://extensions` or `edge://extensions`. Enable **Developer mode**, choose **Load unpacked** and select the extracted folder containing `manifest.json`. Open the extension on an ordinary website. Some browser-owned pages restrict extensions.

Use **Time** to apply or reset a page clock. Use **Privacy** to filter trackers in the current tab, check known tracker aliases and copy a clean URL. Reload the page to apply filtering from the start of the next load. Without the desktop app these controls still work independently.

<p align="center">
  <img src="docs/chrome-time.png" alt="Shifrus time zone picker on a sample tab" width="82%">
</p>

[Extension privacy policy](docs/EXTENSION-PRIVACY.md) · [Permissions, screenshots and review instructions](docs/STORES.md)

## One-click shield (preview)

Select **Turn on browser shield** in the popup. Shifrus filters known third-party trackers and fingerprinting requests across sites. Firefox also applies cookie restrictions, tracking protection and fingerprint resistance where supported. The latter may affect time zones and site compatibility. Reload open pages. The extension remembers the switch for this browser profile and reinstalls its rule when it starts.

The Windows shield also activates this protection in paired Firefox. Chrome and Edge use the browser switch independently. If both the Windows and browser switches are enabled, each keeps Firefox protected until you turn it off. The shield leaves uBlock, tab controls and pre-existing fingerprint settings in place.

### Manual fingerprint controls

With the shield off, open **Tab privacy → Fingerprint protection**. These two optional controls apply across sites in the current profile, independently of uBlock, tab pauses and the Windows app.

- **Block known scripts** filters third-party requests to four FingerprintJS and Sift hosts until browser restart. Reload existing tabs. Scripts served by the site itself can still access Canvas and WebGL.
- **Firefox fingerprint resistance** uses the native Firefox setting. It persists across restarts, limits device details and can affect time zones and site compatibility. Turn it off here to restore your original settings. Shifrus leaves existing user protection in place.

## Time zones and split tunneling

Suppose a site uses a VPN exit in Tokyo while the IP lookup service connects directly from your home network. Applying the lookup result to the site would set the wrong local time.

| Mode | How it works |
| --- | --- |
| **Time zone** | Pick a city or UTC. The clock follows that zone’s daylight saving rules without an IP lookup. |
| **By IP** | With your permission, a region provider sees the address used to reach it. This can differ from the address seen by the current website. |
| **Compare routes in Shifrus** | In paired Firefox, the local helper compares supported rules for the site and time provider before and after the lookup. A mismatch or route change invalidates the automatic result. |
| **Date and time** | Set a manual time for the current page. Use Reset to return to the browser’s clock. |

On Windows, route inspection supports locally available rules from FlClash and selected Clash Verge and v2rayN configurations. With a system proxy alone or a route Shifrus cannot verify, choose the exit city manually. Matching routing rules cannot prove identical public IPs. The app leaves your VPN settings unchanged.

The extension checks the main page’s time zone. Background workers and some frames may use the original browser clock. Websites still see the IP that connects to them and can recognize signed-in accounts.

## Windows tools

<p align="center">
  <img src="docs/windows.png" alt="Windows privacy controls" width="32%">
  <img src="docs/shield.png" alt="Filter categories and exceptions" width="32%">
  <img src="docs/restore.png" alt="Review and restore individual changes" width="32%">
</p>

| Tool | Purpose and limits |
| --- | --- |
| Tracker filter | 167 exact domains in three categories, including 42 app analytics rules. Manual exclusions survive updates. Apps with their own DNS or direct network connections may bypass hosts. |
| Windows privacy | Limit the advertising ID, tailored tips, language-list access and app-launch tracking. Some sites may choose a different language and Windows may show fewer suggestions. |
| Permissions | Review available Windows records of camera, microphone, location and screen-capture access. These records may be incomplete. |
| Connections | Inspect current TCP connections by app and compare a website’s routing rules. |
| Claude Desktop | Windows blocks selected third-party analytics hosts for clients using the system resolver. The count is the number of active rules, not observed requests. Claude can still read local information and send diagnostics through its own servers. The Firefox rule for claude.ai covers the website only. |
| Offline tools | Run compatible portable programs in an AppContainer or prepare a Windows Sandbox configuration. These tools are optional. |

For a separate session, choose **Settings → Tools → Browser → Separate window**. You can block cookies, allow a sign-in for one session or use a persistent separate profile. These choices do not erase cookies in your regular profile.

### Claude and Sift (unreleased)

The source build adds `s-cdn.anthropic.com` to **App analytics** on Windows. The Claude Desktop panel shows whether the hosts rule is active. The Firefox Claude switch and the extension’s third-party tab filter on `claude.ai` also cover this Sift host. Reload the page after turning on the tab filter. A local rule cannot prevent device checks built into the app or sent to a shared service address. If sign-in fails, try excluding the host on Windows and disabling the relevant browser filters.

## Updates and removal

- Click the version in Settings to check GitHub. Download and restart require a second, explicit action. Shifrus verifies a version-bound Ed25519 signature over the SHA-256 manifest and then checks the downloaded EXE. The Windows executable has no Authenticode signature.
- To refresh a manually loaded browser extension, use the matching browser package. A Windows executable update does not replace a copy you extracted into a different folder.
- If you move Shifrus, check **Start in tray with Windows** and reconnect the Firefox helper. Keep the executable in a stable location.
- Before deleting the folder, disable automatic launch, disconnect Firefox and choose **Exit** from the tray. Check that the changes have been restored. Force-quitting can leave changes in place.

## Build and test

Use Go 1.25 or newer, Node.js 24 and PowerShell 7. The Go dependencies, local domain lists and artwork are included. Run from the repository root on Windows x64.

```powershell
go test ./...
go vet ./...
node --test extension/tools/extension.test.mjs extension/tools/privacy.test.mjs
pwsh -File extension/tools/package.ps1 -Destination ./dist
New-Item -ItemType Directory -Force desktop/bundles
Copy-Item dist/Shifrus-1.5.0-Firefox.zip desktop/bundles/Firefox.zip
Copy-Item dist/Shifrus-1.5.0-Chrome.zip desktop/bundles/Chrome.zip
go test -tags=engines ./desktop
go build -tags=engines -trimpath -ldflags "-s -w -X main.appVersion=1.5.0 -H=windowsgui" -o Shifrus.exe ./desktop
```

The Windows x64 panel uses WebView2 when available. It releases the hidden view after six idle seconds if no edit is pending. A browser window is available as a fallback. The [macOS build script](build.sh) is separate. The published Windows package and its system integrations were tested on Windows x64. Cross-compilation alone does not verify behavior on other platforms.

| Directory | Contents |
| --- | --- |
| [desktop](desktop/) | Desktop entry point, panel, tray and system integration |
| [extension](extension/) | Shared browser code, Firefox manifest, generators and tests |
| [internal](internal/) | Browser discovery, network routes, region lookup and updater |
| [docs](docs/) | User guides, privacy details, previews and verification notes |
| [vendor](vendor/) | Go dependencies and their licenses |

[Report a problem](https://github.com/jabrailkhalil/shifrus/issues) · [Verification notes](docs/TESTING.md) · [Windows privacy details in Russian](docs/PRIVACY.md)

## Contributors and projects

| Project | Contribution |
| --- | --- |
| [Shifrus](https://github.com/jabrailkhalil/shifrus) | [Jabrail Khalilov](https://github.com/jabrailkhalil) and [contributors](https://github.com/jabrailkhalil/shifrus/graphs/contributors) |
| [VPN Time Sync](https://github.com/Vladislavbro/vpntime/tree/c981667c167aedf020690b432f8024413f2d8305) · [Vlad Palamarchuk](https://github.com/Vladislavbro) | Original project, region detection and Chromium profile handling |
| [Time Travel](https://github.com/cpulvermacher/time-travel) | Clock adjustment in the current tab |
| [AdAway](https://github.com/AdAway/adaway.github.io) and [AdGuard](https://github.com/AdguardTeam/cname-trackers) | Tracker domains and known subdomain aliases |
| [Link Wash](https://github.com/Its-sultan/Link_Wash) and [tldts](https://github.com/remusao/tldts) | URL cleanup and local data generation |
| [Mihomo](https://github.com/MetaCubeX/mihomo), [Go YAML](https://github.com/yaml/go-yaml) and [klauspost/compress](https://github.com/klauspost/compress) | Network rules, YAML parsing and compressed lists |
| [txn2/txeh](https://github.com/txn2/txeh) | Parsing existing hosts entries |

[Component versions, changes and license notices](docs/THIRD_PARTY.md)
