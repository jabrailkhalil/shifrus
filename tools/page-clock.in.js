// Serialized by chrome.scripting. This function runs only in the selected page.
// No extension capabilities or provider responses are exposed to the page.
export function setPageClock(expectedOrigin, change) {
    'use strict';
    if (location.origin !== expectedOrigin || window !== window.top) return false;
    const slot = Symbol.for('vpntimesync.pageClock.v1');
    if (typeof window[slot] === 'function') return window[slot](change);
    if (!change) return true;

    let current = null;
    const getTimezone = () => current?.zone ?? null;
    const fakeNowDate = () => new OriginalDate(OriginalDate.now() + (current?.offset ?? 0));

    // TIME_TRAVEL_MODULES

    function restore() {
        current = null;
        if (window.Date === FakeDate) window.Date = OriginalDate;
        if (Intl.DateTimeFormat === FakeIntlDateTimeFormat) Intl.DateTimeFormat = OriginalIntlDateTimeFormat;
        unpatchTemporal();
        if (window[slot] === update) delete window[slot];
        window.removeEventListener('pagehide', restore);
    }

    function update(spec) {
        if (!spec) {
            restore();
            return true;
        }
        try {
            if (spec.zone) new OriginalIntlDateTimeFormat('en', {timeZone: spec.zone});
            if (!Number.isFinite(spec.offset)) return false;
            if (current === null) {
                window.Date = FakeDate;
                Intl.DateTimeFormat = FakeIntlDateTimeFormat;
                patchTemporal();
            }
            current = {zone: spec.zone || null, offset: spec.offset};
            return window.Date === FakeDate && Intl.DateTimeFormat === FakeIntlDateTimeFormat;
        } catch {
            restore();
            return false;
        }
    }

    Object.defineProperty(window, slot, {value: update, configurable: true});
    window.addEventListener('pagehide', restore);
    return update(change);
}
