# Shifrus browser extension privacy policy

Mozilla Firefox and Chromium browsers

## Preview after 1.5.0

**Connection check** runs only when you click Run check under Time. The extension contacts [dnsleak.dev](https://dnsleak.dev/api) and resolves temporary names issued for this check. That provider sees the public address and DNS resolvers and keeps the test for ten minutes. It also contacts Google STUN via WebRTC, which can reveal an address outside the tunnel. Results are shown in the popup and are not saved by Shifrus. No tab address, history, file or API key is sent. Matching addresses cannot prove VPN coverage. Time synchronization and diagnostics are independent.

**Fake CAPTCHA warnings** follow the browser shield. On regular web pages the bundled script looks for nearby signs of an impersonated human verification prompt, the Run shortcut, pasting and confirmation. It checks visible text in the main document locally. It never reads the clipboard or sends the text off the page. This heuristic can miss attempts or flag explanatory pages. It does not block Windows commands.

**Automatic time by IP** is off by default. When enabled, the extension asks GeoJS for the browser connection's time zone and can fall back to ipwho.is. Each provider contacted sees the public IP. The profile shares one check at activation, roughly every minute and on request. Regular HTTP(S) tabs use that zone in their top document unless a tab has its own clock. The extension reads tab addresses locally to apply the clock. Automatic mode stores a boolean locally and the current zone and check time in session storage. The profile check sends no site names. An unavailable zone returns automatic clocks to normal. Private tabs are excluded. A split tunnel can route sites differently. Page scripts running before injection, frames and workers may still see the browser zone.

**Choose region manually** saves the selected time zone locally across browser restarts and stops automatic profile IP checks. Reset clears this choice. Explicit tab settings, including any separate IP checks, take precedence. Switching the time zone does not change your IP address, VPN route or computer clock.

**Windows pairing** supports Firefox, Chrome and Edge. Chromium asks for optional Native Messaging permission when you connect. The local channel carries shield settings and confirmations. Only an explicit route check for an individual tab sends its hostname to the local app. Explicit app exit pauses automatic time in a connected session until reconnection, manual reactivation or browser restart. To stop all IP checks permanently use the extension's global stop button.

**macOS pairing (local preview)** supports Firefox, Chrome and Edge. Registration is per browser and macOS user. Selecting Connect and enable shield installs a Native Messaging manifest for the exact extension ID. Chrome and Edge ask for the optional permission. The browser starts a copy of the app to relay messages over a private Unix socket to the running panel. The shield and the claude.ai filter follow this connection. A green status requires an extension acknowledgement. Multiple profiles may disagree, which appears as a settings conflict. A route check for one selected tab can send its hostname locally. The bridge stores no page history, API keys or IP addresses.

The Mac extension stores a pairing flag in local extension storage. After a normal panel exit, a connected extension releases the desktop shield and pauses automatic time checks. While paired it retries the local channel after about a minute. A fresh connection can resume previously authorized automatic time. Unlink with both the panel and browser open to remove the manifest and stop automatic retries. The standalone shield and uBlock have independent settings.

The browser shield is optional. It stores a local on/off preference for the current profile. When requested by that preference or the paired desktop shield, a session rule covers the bundled AdAway tracker list and the fingerprinting hosts below. The extension checks the live rule and restores the saved choice on startup. The switch never requests a page address, IP lookup or new permission. Firefox also applies cookie and tracking protection where supported. Strict fingerprint resistance requires a separate choice. Older automatic resistance settings are released on upgrade if the shield recorded ownership. The extension records which preference layers to release when both switches are off. No prior cookie values or browsing history are stored. Independently selected protections can remain active.

With the shield off, manual fingerprint controls are available. The script filter uses a browser session rule for third-party scripts, images, pings and fetch/XHR requests to `openfpcdn.io`, `fpjscdn.net`, `cdn.siftscience.com`, `s-cdn.anthropic.com` and their subdomains. The first two are [FingerprintJS delivery hosts](https://docs.fingerprint.com/docs/migrating-from-fingerprintjs-to-fingerprint-pro). This rule applies across sites until disabled or the browser restarts. The Claude-specific filter and Windows hosts selection can independently block the same destination.

Firefox users can also turn on [resistFingerprinting](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/API/privacy/websites) for the profile. Firefox persists this preference across restarts. Turning it off in Shifrus releases the extension's setting. Existing protection or a setting managed elsewhere remains read-only. These controls work independently of the Windows app, uBlock and tab filters. Neither control builds or transmits a fingerprint or a browsing log.

## Version 1.5.0

The extension includes a modified uBlock Origin engine on Firefox and uBlock Origin Lite on Chromium. It can read and change data on all sites to match requests, hide ads and apply local filtering rules, including when the popup is closed. Filtering is active by default. An upgrade can require confirmation of additional permissions. Use the uBlock panel to pause filtering for a site and its dashboard to manage lists and exceptions. The extension can operate without the Windows app. Removing or quitting the Windows app does not turn off the independent engine.

Matching happens in your browser. The engine can store filter subscriptions, local settings, site exceptions, user rules and counters. The Firefox logger can show the URLs of requests while you use it. Shifrus has no account, analytics endpoint or remote log collector. Filter updates, manual subscriptions and list downloads contact the hosts of those lists. They receive your IP and ordinary request metadata. Firefox uses the engine’s asset updater. Chromium includes compiled rules and can refresh imported subscriptions. Review the owner and URL before adding a custom list. Browser stores separately handle package updates.

The tab clock, link cleaner and optional Firefox connection retain the choices described below. IP checks start only after a clock action. The engine already has broad host access, so turning off time checks stops the checks without withdrawing that access. Disable or remove the extension in the browser to revoke it. On Firefox, optional data permissions remain separate. A website can still receive information via its own servers.

## Earlier versions

This policy covers versions **1.4.7** and **1.4.10**. Store review and rollout can differ by browser. Check the installed version in your extension settings.

Shifrus helps you control tracking on the tab you choose. It does not have a Shifrus account, a developer analytics service or an advertising SDK. We do not sell data, use it for advertising or send browsing history to the developers.

## In the browser

When you open Shifrus on a website, the extension uses the active tab permission to display the host and apply your clock and filter choices. It processes the full link locally and copies the cleaned link to the clipboard only when you ask. The lists of tracker domains, tracking subdomains and campaign parameters are bundled with the extension.

The browser session can hold a tab ID, the page origin (scheme, host and port), a time zone or time adjustment, filter choices and temporary rule IDs. The extension can ask the browser for a count of matching requests. Resetting the clock and turning off the filters are separate controls. Leaving the site or closing the tab clears that tab’s clock and tracker settings during normal operation. Session storage expires with the browser session. Browser permissions and the names of Firefox settings managed by Shifrus can persist so the extension can release its own changes. Shifrus does not read or export cookie values or passwords.

Manual date and time and fixed time zones work locally. Some pages, frames and background workers may still see the browser’s original time. The extension does not route traffic or change your public IP.

## Optional network time

**By IP** defaults to **Check once and set zone** in a new tab. A single check requests access to [GeoJS](https://www.geojs.io/) only. With optional Firefox route checking, both GeoJS and [ipwho.is](https://ipwhois.io/) permissions are requested so the local route check can select one eligible provider. Only one lookup is attempted. On success the tab uses a fixed local time zone, even after a page reload or a change of VPN. The browser may retain the optional permissions. A provider receiving a request sees your public IP and ordinary network metadata. Requests omit cookies, the referrer and the site name.

Select **Check again every minute** and apply to follow changes. This permits fallback to the second eligible service. Automatic checks can run at activation, after page reloads and about once per minute while enabled. Closing the popup leaves this mode active. Use **Reset clock**, apply a manual setting, close the tab or revoke the permissions to stop it. A provider may already have received the request.

Choose **Turn off IP checks in all tabs** to stop automatic checks, cancel pending lookups and ask the browser to withdraw the optional provider permissions. This also requests removal of the optional Firefox data permissions for location and route comparison. Check the browser’s extension settings if removal fails. Manual clocks and content filters stay active. This control only affects the extension in the current browser profile. Stop a separate desktop profile from the desktop app.

## Optional Firefox desktop integration

Firefox can connect to a registered local Shifrus helper. The desktop shield can request tracker protection, a cookie preference and a third-party tracker rule for the Claude website. The extension reports whether each change took effect. These operations do not require a page address. Turn off the shield to release its changes. Check Firefox settings if restoration fails.

The 1.4.7 submission supports optional route comparison with Shifrus for Windows. If you apply **By IP** with route comparison enabled and grant the optional browsing activity permission, the extension sends the selected tab’s **hostname only** and a random request ID to the local helper. It omits the path, query and page content. The helper checks local routing information without contacting the site, logging the hostname or saving it to disk. It returns a result, the allowed providers and a temporary route identifier. A matching rule cannot establish the actual public IP seen by the site. See the [desktop privacy documentation](PRIVACY.md).

## Changes in 1.4.10

**Optional ad blocking.** This browser-wide mode is off by default. Once enabled, the browser checks eligible third-party requests using bundled derivatives of EasyList and RU AdList. EasyPrivacy and AdAway are extra choices that require explicit selection on both new and upgraded installations. The extension stores the switch and list identifiers locally. A pause requested by the user stores a domain in a browser session rule, including its subdomains in scope. It applies across tabs until removal, disabling ad blocking or browser restart. The extension does not send site names or ad request logs to list providers or the developer. Updates arrive with the extension. The desktop shield and per-tab tracker controls are independent.

**Clock verification.** The extension compares the top document’s calendar date, weekday, time and UTC offset with the selected zone after applying it and when opening the popup. It uses a single instant and discards the sample locally. On a failed check during application, it clears the success badge and attempts to restore the page clock. In IP mode the browser session records the time of the last successful lookup. Reloading the site can refresh data older than a minute. Page code can affect the measurements. The check does not cover workers, embedded documents or functions cached before activation.

**Permissions and cancellation.** The extension checks permissions before a lookup and again before applying the result. Revoking access to either time service or the Firefox location permission (`locationInfo`) stops network time checks. Revoking the Firefox browsing activity permission (`browsingActivity`) stops checks only in tabs using route comparison. Resetting the clock, applying a manual setting, leaving the site or closing the tab cancels its pending lookup. Late replies are discarded. A shared refresh can finish for another eligible tab.

**Firefox on Windows and macOS.** Route comparison is off by default for a new tab. If you enable it and apply **By IP**, the extension sends the hostname to the local helper before and after the provider lookup. On Mac, the helper checks for signs of a proxy or tunnel. If none are detected and the checks succeed, the result covers the time service alone. It cannot confirm that the site takes the same route. If a route is unclear, blocked or changes, the extension skips the lookup or discards the result. You can apply **By IP** without route comparison to keep the hostname out of the helper, or select **Time zone** to avoid provider requests.

**Filter status.** The extension checks temporary browser rules against the saved choices for that tab and site. If they differ, use **Restore** or **Turn off both filters**. If the rules or local list cannot be read, refreshing the status leaves them unchanged. An unavailable block count does not mean zero matches. Pausing keeps the origin and filter choices for resuming. The count starts over when the rules are reinstalled. Firefox checks the separate Claude rule before reporting it active.

**Ending a desktop session.** When the Firefox extension receives a normal quit message from the app, it stops network time, attempts to clear its temporary tab settings and stops automatic reconnection for the browser session. It can retry a failed local cleanup. After restarting the app, use **Connect** in standalone mode or **Retry** if an error appears. A dropped connection or switching the shield off leaves independent tab choices in place.

## Control and contact

Use the popup to stop a filter or reset time. You can revoke optional access in the browser's extension settings or remove the extension. Questions and reports are welcome at [Shifrus issues](https://github.com/jabrailkhalil/shifrus/issues). Please leave out private addresses, tokens and personal information.
