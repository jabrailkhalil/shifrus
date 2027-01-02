# Shifrus browser add-ons

The desktop and extension releases have separate approval processes. The ZIP packages in GitHub Releases are source packages for manual loading. They are not signed Firefox installers.

## 1.5.1 listing and reviewer notes

Block ads and trackers in your browser. Open **Filters** to pause a site, manage filter lists or review settings. The popup also lets you filter a tab, remove link tracking parameters and choose a page time zone. No account required. This independent project incorporates modified versions of uBlock Origin for Firefox and uBlock Origin Lite for Chrome. It is not maintained by the upstream developers.

**What's new** · Open Filters within the popup. Choose a time zone for regular tabs, override a single tab or reset to browser time. Recurring IP checks require opt-in. This version requests access to all sites. Firefox uses Manifest V2, Chrome uses Manifest V3. The desktop app remains optional. The Shifrus time tool uses an external lookup only if you choose IP time. See [privacy](EXTENSION-PRIVACY.md) and [source and credits](../extension/engine/README.md).

1. Visit a regular web page. Open Filters, pause and resume for the site and reload. The dashboard manages lists and exceptions. Firefox uses blocking web requests, tab navigation, menus, public suffix and DNS APIs. Chromium uses DNR, offscreen processing and user scripts. Both use host permissions to filter embedded content across sites and local storage for lists and preferences.
2. Copy a link containing campaign parameters. Test a manual zone and reset it. Browser alarms support scheduled checks. Firefox can optionally request location data for IP time and browsing activity for comparing routes locally.
3. To test native messaging, use the Windows release and choose **Connect Firefox**. The optional bridge applies reversible privacy settings. All filtering and manual time features can be tested with no account or desktop helper.
4. The attached source archive includes the exact upstream release inputs, corresponding upstream source trees, license notices, adaptation scripts, offline build instructions and per-file hashes.

## Tagged store releases

Use Node.js 24.24.0, Python 3 and PowerShell 7 on Windows. Run these commands in a clean checkout with an empty output directory.

```powershell
node --test (Get-ChildItem extension/tools/*.test.mjs).FullName
python -B -m unittest discover -s extension/release
pwsh -File extension/tools/package.ps1 -Destination ./dist -EngineCache ./cache
python -B extension/release/engine_source.py ./dist ./cache
python -B extension/release/submit.py verify ./dist extensions-v1.5.1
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

### Chrome review queue

If Google reports an earlier submission pending, the queue workflow checks twice daily for up to 28 days (at most 56 attempts). It can only retry the Chrome job of the newest owner-pushed release tag whose commit still matches. It uses Actions permissions to rerun that job. The existing tagged job obtains the short-lived store token and checks the current store status before uploading. The queue workflow has no publisher secrets. It leaves other submissions in place and stops on success, a new tag, artifact expiry or a different error. Inspect other errors in the publisher dashboard.
