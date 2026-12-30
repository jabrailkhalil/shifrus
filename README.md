<p align="center">
  <a href="README.md">English</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center"><img src="desktop/web/favicon.png" width="64" alt=""></p>
<h1 align="center">Shifrus</h1>
<p align="center">A tracker filter and reversible privacy settings for macOS and Windows.</p>

<p align="center">
  <strong><a href="https://github.com/jabrailkhalil/shifrus/releases/tag/v1.4.8">Desktop builds for macOS and Windows</a></strong> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#connect-firefox">Firefox</a> ·
  <a href="docs/desktop.md">Build and test</a>
</p>

The shield applies your choice of system settings and filters known tracker domains. You can close the panel and check the local shield from the Mac menu bar or Windows tray. Connecting Firefox is optional. Its status appears separately in the panel.

<p align="center">
  <img src="docs/mac-home.png" width="31%" alt="Shifrus on Mac">
  <img src="docs/mac-filter.png" width="31%" alt="Tracker search on Mac">
  <img src="docs/win-settings.png" width="31%" alt="Settings on Windows">
</p>

## Quick start

Choose your archive under **Assets** in [Shifrus 1.4.8](https://github.com/jabrailkhalil/shifrus/releases/tag/v1.4.8). See the [desktop guide](docs/desktop.md) for checksums, installation and build instructions.

| Platform | File | Installation |
| --- | --- | --- |
| Mac with Apple silicon or Intel | `Shifrus-macos-universal.zip` | Extract `Shifrus-macos-universal.zip`. Move **Shifrus.app** to **Applications** before opening it. Keep the bundle name. |
| Windows x64 | `Shifrus-1.4.8-Windows.zip` | Extract `Shifrus-1.4.8-Windows.zip` into a permanent local folder and open **Shifrus.exe**. Install WebView2 Runtime for the native panel. |

Install manually. The Mac app uses an ad hoc signature and lacks Apple notarization. Windows does not trust the temporary self-signed Authenticode certificate. Do not install the certificate. If the OS blocks launch, check the source and build locally.

1. Open **Settings** to choose what the shield changes. See the [platform differences](#what-changes) below.
2. Select the shield. Adding or removing entries in the system `hosts` file can prompt for administrator approval. Check **ⓘ** for individual results, especially after cancelling a prompt.
3. In **Settings → Tracker filter → Domains and exceptions**, search for a domain, category or pasted URL. Try `analytics`. Matches are highlighted locally. Clear a checkbox and save to allow that domain. Entries managed outside Shifrus are marked **External**.
4. Select the shield again to restore settings. **Keep until exit** leaves the filter active when the shield is off. To restore that filter too, use **Quit Shifrus** on Mac or **Exit** on Windows.

## Mac permissions and Safari

**Settings → Tracker filter → Keep until exit** leaves the rules in `hosts` while the shield is off. Turning the shield back on with the same rules avoids rewriting `hosts`. Editing the domain list or quitting may require approval again. Leave the option off to restore everything on each toggle. Shifrus never saves your password.

Open **Settings → Tools → Safari** to check the status of the four experimental [Safari content blockers](docs/ADBLOCK.md). Enable any of the four Shifrus lists in **Safari → Settings → Extensions**, then reload open pages. The ad hoc test build has no Developer ID signature. Safari may not offer these items. “Unknown” means that Safari did not confirm the state. The desktop shield and these switches work independently.

The blockers supply local rules to Safari and have no access to browsing history or page scripts. Shifrus does not change Safari preferences. The system filter covers selected hostnames when Safari uses system name resolution.

## Menu bar and tray

| Action | macOS | Windows |
| --- | --- | --- |
| Bring back the panel | Click the menu bar icon or open the app again. | Click the tray icon or launch the EXE again. |
| Read local status | Hover over the icon or Control-click it. | Hover over the icon or right-click it. |
| Quit and request restoration | Choose **Quit Shifrus** from the icon menu or press **⌘Q**. | Right-click the tray icon and choose **Exit**. |
| Start at sign-in | Opt in under **Settings → Open in menu bar at login**. | The first normal launch from a permanent folder enables startup for your account when available. Change **Settings → Start in tray with Windows**. |

Closing or minimizing the native panel keeps Shifrus running while the icon is available. The icon reports the last local check, including a filter left active with the shield off. Open the panel for errors and Firefox confirmation. After a successful exit, launching at sign-in starts the controller with the shield off.

## What changes

| Feature | macOS | Windows |
| --- | --- | --- |
| Account settings | Hide recent apps in the Dock, skip new Finder `.DS_Store` files on network and USB drives, and prefer local saves in compatible apps. | Limit the advertising ID, tailored suggestions, language-list access and app-launch tracking. |
| Tracker filter | Check Shifrus entries and conflicts in `/private/etc/hosts`. | Check the filter in the Windows hosts file and inspect local DNS results. |
| Permissions | Open relevant System Settings panes. | Open Windows settings and inspect available recent access records. |
| Connections | A partial count of established external TCP connections visible to your account. | TCP connections by app and supported local split-routing rules. |
| Offline tools | Available on Windows only. | AppContainer for compatible portable tools and a Windows Sandbox configuration. |
| Updates | Quit, then replace the app bundle manually. | Click the version to check GitHub. Download and restart require a separate action and a verified release package. |

Finder and Dock may need a new login. Existing iCloud documents and existing `.DS_Store` files stay in place. The filter lists 149 exact domains across site counters, app analytics and ad networks. Programs using a separate resolver or direct connections can bypass it. A hosts check cannot confirm what each app actually blocked.

## Connect Firefox

This branch bundles **test extensions 1.4.10** for Firefox and Chromium. The packages submitted for store review remain at 1.4.7. Permissions are unchanged. Reload a test copy manually to use the new rule checks. See [extension privacy](docs/EXTENSION-PRIVACY.md). The desktop app can register a per-user Firefox Native Messaging host so that a connected profile can follow the shield's tracking and cookie settings. Keep an eye on the confirmation in Shifrus, especially with several Firefox profiles open.

1. Choose **Connect Firefox**. For an existing add-on, choose **Connect installed add-on** and click its icon in Firefox.
2. Otherwise choose **Prepare temporary ZIP**, then **Open Firefox and copy folder path**. You can also use **Show ZIP in Finder** or **Show ZIP in Explorer**.
3. In Firefox, open `about:debugging#/runtime/this-firefox` and select **Load Temporary Add-on**. On macOS press **⇧⌘G**, paste with **⌘V** and press **Return**. On Windows paste the path into **File name** with **Ctrl+V** and press **Enter**.
4. Select **Shifrus.zip** without extracting it. Return to the panel to check the connection. Firefox removes temporary add-ons on restart.

### Chrome and Edge

For this test build, extract the 1.4.10 Chrome package or use the extension/src folder in this branch. Open `chrome://extensions` or `edge://extensions`, enable **Developer mode**, choose **Load unpacked** and select the directory containing `manifest.json`. Use the extension on an ordinary website. Some browser-owned pages restrict extensions.

The extension can independently filter a tab, clean links and change the time shown to a page. **Settings → Tools → Browser → Separate window** offers a separate profile with its own cookie choices. The current Firefox profile keeps its sign-ins. The optional site rule for claude.ai applies to the website only.

### Ad blocking

Open **AdBlock → Block ads** to turn on third-party network filtering across sites. EasyList and RU AdList are preselected. EasyPrivacy and AdAway require an explicit choice. No subscription requests are made. Pause on a site to troubleshoot and reload it. Pauses cover that domain and subdomains until browser restart. The two tab tracker filters remain independent. [Coverage, sources and checks](docs/ADBLOCK.md).

### Time zones and split tunneling

Choose a city or UTC to set a page clock without an IP lookup. **By IP** sends a request to a region provider with your permission. A split tunnel can send the website and the lookup through different exits. When the route is unclear, choose the exit city manually. Workers and some frames may retain the browser's original time.

Since 1.4.8 the extension checks the top document’s date, weekday, time and UTC offset. Changing zones can change the local date while preserving the same instant. Check the popup for the current tab’s status.

Windows can evaluate supported local FlClash, Clash Verge and v2rayN rules. macOS checks for proxy and tunnel indicators. Neither check establishes the public IP seen by the website. Shifrus leaves VPN settings and the system clock alone.

## Updates and removal

Before moving or removing the app, turn off startup, disconnect Firefox and quit from the icon menu. Allow removal of the filter if prompted. If restoration fails, keep the app open and retry. A forced exit or quitting despite a warning can leave changes in place. After moving the app, reconnect Firefox and re-enable startup if desired. Manually installed extensions are updated and removed separately.

## Build and test

Use the [desktop build and verification guide](docs/desktop.md) for Go and Node.js prerequisites, CLI commands for both platforms, the native `--smoke` check and its limits. The macOS build starts with `bash build.sh --mac-only`. The Windows executable is built from `./desktop`.

[Report a problem](https://github.com/jabrailkhalil/shifrus/issues) · [Extension privacy](docs/EXTENSION-PRIVACY.md) · [Browser packages](docs/STORES.md) · [Earlier Windows checks](docs/TESTING.md)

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
