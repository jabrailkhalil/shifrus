# Shifrus browser add-ons

The desktop and extension releases have separate approval processes. The ZIP packages in GitHub Releases are source packages for manual loading. They are not signed Firefox installers.

## Extension previews

The packaged popup is shown with a sample page. The desktop connection in Firefox is optional.

<p>
  <img src="chrome-time.png" alt="Chrome extension with the time zone selector" width="49%">
  <img src="firefox-filter.png" alt="Firefox standalone tab filter and link cleaner" width="49%">
</p>

## Store listing

**Shifrus** · Privacy controls for the active tab

Reduce tracking on a site you choose. Block known third-party trackers, check for tracking subdomains and copy links without common campaign parameters. Set a time zone for this page or use network time with your permission. Reset changes from the popup. No account is needed.

The Firefox add-on can also connect to the optional Shifrus Windows app. It can follow the desktop privacy switch, limit cross-site cookies and compare available routing rules before a time lookup. Your regular Firefox profile stays open. Websites still see the connection reaching them.

[Privacy policy](https://github.com/jabrailkhalil/shifrus/blob/main/docs/EXTENSION-PRIVACY.md) · [Support](https://github.com/jabrailkhalil/shifrus/issues)

## Review notes

The single purpose is managing privacy signals and tracking in the current tab. The extension runs locally without a login. Chrome does not request native messaging or general browsing access. There are no remote scripts.

| Permission | Use |
| --- | --- |
| activeTab | Read the user-selected tab origin and clean its current URL on demand |
| scripting | Apply and verify a local page clock after a user action |
| storage | Keep session rules, clock choices and rollback markers |
| alarms | Refresh selected network clocks and reconnect a paired Firefox helper |
| declarativeNetRequest | Block known tracker hosts with scoped session rules |
| Optional HTTPS origins | Only GeoJS and ipwho.is, for the explicit IP mode |
| Firefox privacy | Reversible Firefox tracking and cookie preferences with the Windows shield |
| Firefox nativeMessaging | Communicate with the user-registered local Shifrus helper |
| Firefox optional locationInfo / browsingActivity | IP time lookup / explicit local hostname comparison |

1. Open a normal HTTPS tab with a sample campaign parameter. Confirm that **Copy clean link** omits the parameter. Turn on the tab filter, reload and disable it.
2. Select a time zone, apply and reset. The page clock changes. The computer clock stays unchanged. Deny optional IP access and confirm manual time still works.
3. For the optional Windows path use the matching GitHub Windows build. In Shifrus click **Connect Firefox** to register the local helper. With the add-on already installed, click its toolbar icon. Verify both shield states, then disconnect under Settings. An unregistered helper leaves the extension usable on its own.

## Build and distribution

Run `node --test extension/tools/extension.test.mjs extension/tools/privacy.test.mjs` with Node 24, then `pwsh -File extension/tools/package.ps1 -Destination ./dist` in a clean checkout. Use an empty output directory. Packages contain the reviewed files in `extension/src` with the Firefox manifest substituted for Mozilla. See [source attributions and reproduction steps](THIRD_PARTY.md) for generated clock and rule data. Include the exact tagged sources and generation inputs when requested by reviewers.

Use the [Mozilla developer hub](https://addons.mozilla.org/en-US/developers/) to submit the Firefox package and the [Chrome Web Store dashboard](https://chrome.google.com/webstore/devconsole) to submit the Chrome package. Provide the public policy URL, disclose IP time services and the optional Firefox local helper. Retain the Firefox ID `shifrus@clickn.dev`. Distribute permanent Firefox installs only through Mozilla or a Mozilla-signed XPI.
