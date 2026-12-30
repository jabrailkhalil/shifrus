# Shifrus browser add-ons

The desktop and extension releases have separate approval processes. The ZIP packages in GitHub Releases are source packages for manual loading. They are not signed Firefox installers.

## Extension previews

The packaged popup is shown with a sample page. The desktop connection in Firefox is optional.

<p>
  <img src="chrome-time.png" alt="Chrome extension with the time zone selector" width="49%">
  <img src="firefox-filter.png" alt="Firefox standalone tab filter and link cleaner" width="49%">
</p>

## Store listing

**Shifrus** · Browser privacy controls

Choose from four bundled lists to filter third-party ads and trackers across sites, or pause ad filtering on one site. All four lists start disabled. Block known third-party trackers, check for tracking subdomains and copy links without common campaign parameters. Set a time zone for this page or use network time with your permission. Reset changes from the popup. No account is needed.

The Firefox add-on can also connect to the optional Shifrus Windows app. It can follow the desktop privacy switch, limit cross-site cookies and compare available routing rules before a time lookup. Your regular Firefox profile stays open. Websites still see the connection reaching them.

[Privacy policy](https://github.com/jabrailkhalil/shifrus/blob/main/docs/EXTENSION-PRIVACY.md) · [Support](https://github.com/jabrailkhalil/shifrus/issues)

## Review notes

The extension manages browser privacy through tracking filters, link cleanup and page time settings. Version 1.4.10 also offers profile-wide third-party ad filtering. The four bundled lists start disabled. In **Ads**, enable one list, reload a page, then turn the list off. These controls work without a desktop helper. The extension runs locally without a login. Chrome does not request native messaging or general browsing access. There are no remote scripts.

| Permission | Use |
| --- | --- |
| activeTab | Read the user-selected tab origin and clean its current URL on demand |
| scripting | Apply and verify a local page clock after a user action |
| storage | Keep temporary tab rules, clock choices and rollback markers, plus local list preferences across restarts |
| alarms | Refresh selected network clocks and reconnect a paired Firefox helper |
| declarativeNetRequest | Manage scoped tracker rules and optional built-in third-party blocklists |
| Optional HTTPS origins | Only GeoJS and ipwho.is, for the explicit IP mode |
| Firefox privacy | Reversible Firefox tracking and cookie preferences with the Windows shield |
| Firefox nativeMessaging | Communicate with the user-registered local Shifrus helper |
| Firefox optional locationInfo / browsingActivity | IP time lookup / explicit local hostname comparison |

1. Open a normal HTTPS tab with a sample campaign parameter. Confirm that **Copy clean link** omits the parameter. Turn on the tab filter, reload and disable it.
2. Select a time zone, apply and reset. The page clock changes. The computer clock stays unchanged. Deny optional IP access and confirm manual time still works.
3. For the optional Windows path use the matching GitHub Windows build. In Shifrus click **Connect Firefox** to register the local helper. With the add-on already installed, click its toolbar icon. Verify both shield states, then disconnect under Settings. An unregistered helper leaves the extension usable on its own.

## Tagged store releases

Use Node.js 24.24.0, Python 3 and PowerShell 7 on Windows. Run these commands in a clean checkout with an empty output directory.

```powershell
node --test (Get-ChildItem extension/tools/*.test.mjs).FullName
python -B -m unittest discover -s extension/release
pwsh -File extension/tools/package.ps1 -Destination ./dist
python -B extension/release/review_source.py ./dist
python -B extension/release/submit.py verify ./dist extensions-v1.4.10
```

[Browser checks and store review](../.github/workflows/extensions.yml) runs Firefox, Edge and Chrome in disposable profiles. It builds clean ZIPs and reproduces all Firefox files from pinned sources. The reviewer ZIP includes an offline build and SHA-256 checks for each file. Only the Firefox submission includes this source attachment. See [source attributions](THIRD_PARTY.md).

1. Update both extension manifests and push the reviewed commit to main. Check the branch run before tagging.
2. Use a new stable tag matching both manifests. For an extension-only release use `extensions-vX.Y.Z`. A shared desktop and extension release can use `vX.Y.Z`. Push a single tag as the repository owner. The Google identity provider checks the triggering account as well as the repository, workflow, tag and environment. The tag must point to a commit on main containing this workflow. Pushing a tag with the default Actions token does not start another workflow.
3. Check both jobs in [Actions](https://github.com/jabrailkhalil/shifrus/actions/workflows/extensions.yml). A successful submission can still be awaiting store review. The workflows never cancel reviews. For a transient error, retry the failed job or use **Run workflow** with the same tag. An existing version in review or published is skipped. Check the dashboard before retrying an interrupted upload.
4. For an extension-only GitHub release leave **Set as the latest release** unchecked. The Windows updater uses the latest desktop release. Users who installed unpacked or temporary ZIPs need to update manually.

## Publisher setup

Restrict tag creation, updates and deletion to repository admins for `extensions-v*.*.*` and `v*.*.*`. Limit each GitHub environment to those tag patterns. Keep branch runs, tests and packaging free of store credentials. Review the workflow, build scripts and contents of the tagged commit before publishing.

| Environment | Required configuration |
| --- | --- |
| shifrus-firefox | Set secrets `AMO_JWT_ISSUER` and `AMO_JWT_SECRET` from [Mozilla API credentials](https://addons.mozilla.org/en-US/developers/addon/api/key/). Keep the existing listed ID `shifrus@clickn.dev`. |
| shifrus-chrome | Enable the [Chrome Web Store API](https://developer.chrome.com/docs/webstore/using-api). Link a dedicated service account in the publisher dashboard. Set environment variables `CWS_SERVICE_ACCOUNT` to its email and `CWS_PROVIDER` to the full Google Workload Identity provider resource. |

For Google, use [GitHub OIDC federation](https://github.com/google-github-actions/auth#workload-identity-federation-through-a-service-account). Limit the provider to this repository's numeric ID and owner ID, the shifrus-chrome environment, the release workflow and the protected tag refs. Grant only that principal the Workload Identity User role on the service account. No project-wide roles or JSON key files are needed. The Chrome job requests only the chromewebstore OAuth scope.

[Mozilla versions](https://addons.mozilla.org/en-US/developers/addon/shifrus/versions) · [Chrome dashboard](https://chrome.google.com/webstore/devconsole) · [Extension privacy policy](EXTENSION-PRIVACY.md)
