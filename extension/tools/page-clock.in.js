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

    // The top document can hold Date instances created before the user clicked
    // the extension. Keep their timestamps intact and redirect local methods
    // only while a zone is active. Never change UTC, ISO or JSON methods.
    const installed = new Map();
    function updateExistingDates(active) {
        const proto = OriginalDate.prototype;
        if (!active) {
            for (const [key, {before, handler}] of installed) {
                if (Object.getOwnPropertyDescriptor(proto,key)?.value === handler) {
                    try { Object.defineProperty(proto,key,before); } catch { /* frozen by the document */ }
                }
            }
            installed.clear();
            return;
        }
        for (const key of Object.getOwnPropertyNames(FakeDate.prototype)) {
            const before = Object.getOwnPropertyDescriptor(proto,key);
            const local = FakeDate.prototype[key];
            if (key === 'constructor' || typeof before?.value !== 'function' || before.value === local) continue;
            if (installed.has(key)) {
                if (before.value !== installed.get(key).handler) throw Error('calendar changed');
                continue;
            }
            const handler = function(...args) {
                if (!getTimezone()) return Reflect.apply(before.value,this,args);
                if (key.startsWith('toLocale')) {
                    return Reflect.apply(before.value,this,[args[0],optionsWithDefaultTz(args[1])]);
                }
                return Reflect.apply(local,this,args);
            };
            Object.defineProperty(proto,key,{...before,value:handler});
            installed.set(key,{before,handler});
        }
    }

    // Date libraries cache Intl formatters and their bound .format methods.
    // An implicit zone follows VPN changes, explicitly selected zones stay fixed.
    // Rebuild from resolved primitives, never re-read page-owned option getters.
    function PageFormatter(locale, options) {
        const explicit = options?.timeZone !== undefined;
        const wrapper = new FakeIntlDateTimeFormat(locale,options);
        if (!explicit) {
            let formatter = wrapper._originalObject;
            let zone = getTimezone();
            const {locale: resolved, timeZone, ...format} = formatter.resolvedOptions();
            Object.defineProperty(wrapper,'_originalObject',{get() {
                const next = getTimezone();
                if (zone !== next) {
                    formatter = new OriginalIntlDateTimeFormat(resolved,{...format,timeZone:next ?? undefined});
                    zone = next;
                }
                return formatter;
            }});
        }
        return wrapper;
    }
    PageFormatter.prototype = FakeIntlDateTimeFormat.prototype;
    PageFormatter.prototype.constructor = PageFormatter;
    Object.setPrototypeOf(PageFormatter,OriginalIntlDateTimeFormat);

    function restore() {
        current = null;
        updateExistingDates(false);
        if (window.Date === FakeDate) window.Date = OriginalDate;
        if (Intl.DateTimeFormat === PageFormatter) Intl.DateTimeFormat = OriginalIntlDateTimeFormat;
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
            if (!Number.isSafeInteger(spec.offset) || (spec.zone && spec.offset !== 0)) throw Error('invalid clock');
            if (spec.zone) new OriginalIntlDateTimeFormat('en', {timeZone: spec.zone});
            if (current === null) {
                window.Date = FakeDate;
                Intl.DateTimeFormat = PageFormatter;
                patchTemporal();
            }
            updateExistingDates(Boolean(spec.zone));
            current = {zone: spec.zone || null, offset: spec.offset};
            if (window.Date !== FakeDate || Intl.DateTimeFormat !== PageFormatter) throw Error('clock changed');
            return true;
        } catch {
            restore();
            return false;
        }
    }

    Object.defineProperty(window, slot, {value: update, configurable: true});
    window.addEventListener('pagehide', restore);
    return update(change);
}
