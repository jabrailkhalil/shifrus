# Shifrus browser extension privacy policy

Version 1.4.7 · Mozilla Firefox and Chromium browsers

Shifrus helps you control tracking on the tab you choose. It does not have a Shifrus account, a developer analytics service or an advertising SDK. We do not sell data, use it for advertising or send browsing history to the developers.

## In the browser

When you open Shifrus on a website, the extension uses the active tab permission to show the host, clean the current link on request, and apply your clock and tracker preferences. The full link is processed locally. The cleaned link goes to the clipboard only when you ask. Session data can include a tab identifier, origin, time zone or time adjustment, selected filters and a block count. The extension removes the tab settings when you reset them, leave the site or close the tab. Browser storage for the session expires with the session. Authorizations and the names of settings controlled by the Firefox integration can persist so that the extension can release its own changes. Shifrus does not read or export your cookie values or passwords.

The lists that identify known tracker hosts, aliases and campaign parameters are bundled. Turning on a tab filter creates temporary browser rules. Some pages, frames and background workers may still use the original time. The extension does not route traffic or change your public IP.

## Optional network time

Selecting **By IP** and granting permission allows requests to [GeoJS](https://www.geojs.io/) and [ipwho.is](https://ipwhois.io/) for the time zone associated with your connection. The provider receives your public IP and ordinary network metadata. Requests omit cookies, referrer and site information. The extension uses the returned time zone. Checks can run at activation, after page reloads and about once per minute while enabled. Use a fixed time zone to avoid these requests. Reset the clock, close the tab or revoke permissions to stop.

## Optional Shifrus for Windows integration

Firefox can connect to a registered local Shifrus helper. The desktop shield can request tracker protection, a cookie preference and a third-party tracker rule for the Claude website. The extension reports whether each change took effect. Turn off the shield to restore these settings.

If you enable route comparison and grant the optional browsing activity permission, a network time check sends the **hostname only** to the local Windows helper, along with a random request ID. The helper compares local routing rules without contacting the site. It does not log or persist the hostname. Only a result, a provider mask and a process-local route identifier are returned. This does not confirm the real exit IP. You can turn comparison off or use manual time. The desktop application has its own [privacy documentation](PRIVACY.md).

## Control and contact

Use the popup to stop a filter or reset time. You can revoke optional access in the browser's extension settings or remove the extension. Questions and reports are welcome at [Shifrus issues](https://github.com/jabrailkhalil/shifrus/issues). Please leave out private addresses, tokens and personal information.
