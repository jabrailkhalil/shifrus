# Shifrus 1.5.0 · Browser extensions

The **uBlock** tab opens the integrated blocker for the active page. The header returns to Shifrus. Only one general-purpose ad blocker ships in each build. Shifrus still has its own optional tab-specific privacy rules, link cleaner, clock and Firefox desktop connection.

| Browser | Engine | How updates work |
|---|---|---|
| Firefox desktop | [uBlock Origin](https://github.com/gorhill/uBlock/releases) using Manifest V2 | The original asset updater refreshes subscriptions. A new Shifrus build refreshes the engine. |
| Chrome and Edge | [uBlock Origin Lite](https://github.com/uBlockOrigin/uBOL-home/releases) using Manifest V3 | The original compiled lists ship with each engine build. Imported lists use the upstream update scheduler. Fresh profiles start in Complete mode. |

The Chromium Complete setting is a filtering level in uBO Lite. Firefox has the classic dynamic filtering and logger. Both engines require broad website access. The Firefox build also requests blocking web requests, DNS, tab and navigation access. Review the combined manifests before installing. Only the Shifrus popup can request a time check.

## Build and test locally

Use Python 3.11 or later, Firefox, geckodriver, Chrome for Testing, ChromeDriver, Edge and msedgedriver. Put geckodriver and msedgedriver on PATH. Set TEST_CHROME and TEST_CHROMEDRIVER to the two Chrome for Testing executables. TEST_FIREFOX can point to a nonstandard Firefox installation.

From the repository root in PowerShell run

```powershell
./extension/tools/package.ps1 -WithUBlock -Destination ../Shifrus-1.5.0-local
py -3 -B -m unittest discover -s extension/engine
```

The local build reads the latest stable release of each project on GitHub and matches the exact browser asset. It verifies the SHA-256 against GitHub's asset metadata and checks the manifest and adapter boundaries. The checksum protects against a damaged download. Trust in a new release still depends on the upstream account and GitHub. Use `-Locked` to build the snapshots in [engines.json](engines.json) and `-EngineCache` to choose a cache. Refresh that file deliberately after reviewing new versions. An upstream update never increments the Shifrus store version or writes executable code to a running extension.

[assemble.py](assemble.py) composes each archive in a staging area. It preserves the upstream panel, settings, stock rules, license and list manager. The adapters route messages to the right background listener, keep Shifrus rules out of the Chromium strict-block cache, preserve Firefox privacy restoration metadata, and give the engine its own version for migrations. Upstream signatures and store metadata are removed. The stable Shifrus browser code supplies the clock and privacy tools. The old global ad lists are excluded.

[build.py](build.py) runs [smoke.py](smoke.py) with separate temporary profiles and a local HTTP fixture for each browser. The test copy substitutes an unregistered Firefox host and removes native messaging access. It exercises the page clock, reset, per-tab filters, CSS hiding, network blocking, pause and resume, return navigation, and mock resource requests for login, CAPTCHA and payment scripts. It collects screenshots of extension documents in test tabs. There are no real logins, transactions, desktop integrations, live filter downloads or store installations in these tests.

After all checks pass, read `current.json` for the verified directory. It includes the two unsigned archives, unpacked Chromium extension, build metadata, hashes and browser results. A previous verified directory remains available. A downgrade, an unexpected permission change, a broken adapter or a failed browser test stops promotion. If only a production package is needed, the existing store pipeline stays on its own version without `-WithUBlock`.

## Distribution and upstream credits

The Firefox archive loads as a [temporary extension](https://extensionworkshop.com/documentation/develop/temporary-installation-in-firefox/) and loses that installation on restart. Use a separate test profile to avoid mixing the current Shifrus version and another blocker. The Chromium folder supports loading unpacked. No existing uBlock settings are imported automatically.

The integrated engines are modified copies of the browser releases by Raymond Hill and contributors. See [uBlock Origin source](https://github.com/gorhill/uBlock), [uBO Lite source](https://github.com/gorhill/uBlock/tree/master/platform/mv3), [uAssets](https://github.com/uBlockOrigin/uAssets), and LICENSE.txt and SHIFRUS-NOTICE.txt in each archive. Shifrus browser code and the combined extension are distributed under [GNU GPL version 3](../LICENSE). Data sets, fonts and independent libraries retain their own notices. The desktop program is a separate executable. The [1.5.0 source package](https://github.com/jabrailkhalil/shifrus/releases/download/v1.5.0/Shifrus-1.5.0-Mozilla-source.zip) covers **both** browser archives. Run `python -B build.py` inside the extracted sources with Node 24.24.0 available. See [release checks](../../docs/STORES.md). These are independent modified releases.

### Local Windows pairing test

For unpacked Chromium builds pass `--preview` to assemble.py. This adds the public key in preview-key.txt so Chrome and Edge use the same stable test ID in any directory. Build the Windows test EXE with `-tags=engines` and `-ldflags "-X main.chromiumID=edmgceaffmincpdaagnbffejblepknlo"` after embedding these archives. The default build expects the Chrome Web Store identity. Keep preview and store registrations separate. Check the ID before using a different store.
