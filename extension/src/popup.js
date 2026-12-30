const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
import {cleanLink} from './clean-link.js';
import {clockAccess, readPageZone, matchesPageZone} from './region.js';

const byId = id => document.getElementById(id);
const ru = api.i18n.getUILanguage().startsWith('ru');
const t = (en, russian) => ru ? russian : en;
document.documentElement.lang = ru ? 'ru' : 'en';
// Available on internal Firefox pages too. The desktop connection does not
// need a tab ID, an origin or permission to view a website.
if (api.runtime.getBrowserInfo) {
  const box = byId('desktopShield'), retry = byId('desktopRetry');
  const labels = {
    connecting: [t('Checking the shield…','Проверяем щит…'), ''],
    on: [t('Firefox shield on','Щит Firefox включён'),
      t('Tracker and cookie limits apply in regular windows.','В обычных окнах ограничены трекеры и cookie.')],
    off: [t('Firefox shield off','Щит Firefox выключен'),
      t('Firefox uses your own settings.','Действуют ваши настройки Firefox.')],
    offline: [t('Standalone mode','Автономный режим'),
      t('Time and tab protection work without the app.','Время и защита вкладки работают без приложения.')],
    blocked: [t('Check Firefox settings','Щит не включён'),
      t('Your settings or another extension may have priority.','Проверьте настройки Firefox и другие расширения.')],
    restore: [t('Could not restore','Сброс не удался'),
      t('Check Firefox privacy settings.','Проверьте настройки приватности Firefox.')]
  };
  let state, filter;
  function display(value, claude = 'off') {
    state = Object.hasOwn(labels, value) ? value : 'offline';
    filter = claude;
    let [title, hint] = labels[state];
    let status = state;
    if (filter === 'on') {
      if (state === 'off') {
        status = 'on';
        title = t('Filter on for claude.ai','Фильтр на claude.ai включён');
        hint = t('Only known third-party trackers are filtered. Firefox keeps your cookie settings.',
          'Блокируются известные сторонние трекеры. Настройки cookie не меняются.');
      } else {
        hint += t(' The claude.ai filter is on.', ' Фильтр на claude.ai включён.');
      }
    } else if (filter === 'blocked' || filter === 'restore') {
      status = filter;
      hint = filter === 'blocked'
        ? t('Could not enable the claude.ai filter.', 'Не удалось включить фильтр на claude.ai.')
        : t('Could not turn off the claude.ai filter.', 'Не удалось отключить фильтр на claude.ai.');
    }
    box.dataset.state = status;
    byId('desktopTitle').textContent = title;
    byId('desktopHint').textContent = hint;
    byId('desktopHint').hidden = !hint;
    retry.hidden = !['offline','blocked','restore'].includes(status);
    retry.textContent=status==='offline'?t('Connect','Подключить'):t('Retry','Повторить');
    box.hidden = false;
  }
  async function check(action) {
    display('connecting');
    try {
      const current = await api.runtime.sendMessage({action});
      display(current?.desktop, current?.claude);
    }
    catch { display('offline'); }
  }
  retry.textContent = t('Retry','Повторить');
  retry.onclick = () => check('desktopReconnect');
  api.storage.onChanged.addListener((changes, area) => {
    if (area === 'session' && (changes.desktopShield || changes.desktopClaude)) {
      display(changes.desktopShield?.newValue ?? state, changes.desktopClaude?.newValue ?? filter);
    }
  });
  check('desktopStatus');
}
const messages = {
  different:t('Different or blocked routes. Choose the VPN city under Time zone.','Маршруты различаются или заблокированы. В разделе «Часовой пояс» выберите город VPN.'),
  uncertain:t('Cannot compare routes. Select a time zone.','Не удалось сверить маршруты. Выберите часовой пояс вручную.'),
  desktop:t('Connect the Shifrus desktop app to check routes.','Для проверки маршрутов подключите приложение Shifrus на компьютере.'),
  changed:t('Route changed. Check again.','Маршрут изменился. Повторите проверку.'),
  offline: t('Could not check the time zone. Showing the normal page time.', 'Не удалось определить пояс. Страница показывает обычное время.'),
  invalid: t('Enter a valid local date and time.', 'Укажите существующую дату и время.'),
  calendar: t('Could not verify the date and time. Reload this tab and try again.', 'Не удалось подтвердить дату и время. Обновите вкладку и повторите попытку.'),
  permission: t('Allow the two time zone services or use manual mode.', 'Разрешите доступ к двум сервисам часовых поясов или выберите ручной режим.'),
  page: t('Open a regular website and click the extension in that tab.', 'Откройте обычный сайт и нажмите на значок расширения в этой вкладке.')
};
const form = byId('form'), tools = byId('tools'), when = byId('when');
let canVerify = false;
const routeCheck=byId('routeCheck');
byId('routeText').textContent=t('Send this hostname to Shifrus on this computer for a route check','Передать домен в Shifrus на этом компьютере для проверки маршрута');
routeCheck.addEventListener('change',()=>{notice('');displayMode()});
const reset = byId('reset'), apply = byId('apply');
byId('vpn').textContent = t('By IP','По IP');
byId('zoneLabel').textContent = t('Time zone','Часовой пояс');
const zoneChoice=byId('zone');
const ownZone=Intl.DateTimeFormat().resolvedOptions().timeZone;
for(const name of new Set([ownZone,'UTC',...(Intl.supportedValuesOf?.('timeZone')||[])])){
  if(name&&(name==='UTC'||name.includes('/')))zoneChoice.add(new Option(name.replaceAll('_',' '),name));
}
byId('manual').textContent = t('Date and time','Дата и время');
when.setAttribute('aria-label',byId('manual').textContent);
reset.textContent = t('Reset clock','Сбросить время');
const shield = byId('shield'), alias = byId('alias'), refresh = byId('updateStats');
const privacyView = byId('privacyView'), timeView = byId('timeView');
const copy = byId('copyLink'), copyHint = byId('copyHint'), fallback = byId('copyFallback');
let current = {external:false, aliases:false};
let id, origin, state, timer, networkAllowed = false;
let privacyOpen = false, loading = false;
byId('views').setAttribute('aria-label',t('Sections','Разделы'));
timeView.textContent = t('Time','Время');
privacyView.textContent = api.runtime.getBrowserInfo ? t('Tab protection','Защита вкладки') : t('Privacy','Защита');
byId('shieldLabel').textContent = t('Third-party trackers','Сторонние трекеры');
byId('hint').textContent = t('Filter requests to ad and analytics domains on the AdAway list.', 'Блокировать запросы к рекламным и аналитическим доменам из списка AdAway.');
byId('aliasLabel').textContent = t('Tracking subdomains','Трекеры на поддоменах');
byId('summaryLabel').textContent = t('Blocks since the last change','Срабатывания после настройки');
const scopeHelp = t('Only on this site in this tab. Reload the page to filter requests from the start.', 'Только на этом сайте в этой вкладке. Перезагрузите страницу для проверки с начала загрузки.');
refresh.textContent = t('Refresh','Обновить');
fallback.setAttribute('aria-label',t('Link to copy','Ссылка для копирования'));

function drawProtection() {
  shield.checked = current.external;
  alias.checked = current.aliases;
  const uncertain = !!current.unverified || !!current.readError;
  const enabled = !uncertain && !loading && (current.external || current.aliases);
  const clear = byId('clearFilters');
  clear.hidden = !current.unverified;
  clear.disabled = loading;
  clear.textContent = t('Turn off both filters','Отключить оба фильтра');
  privacyView.classList.toggle('enabled', enabled);
  privacyView.setAttribute('aria-label',enabled ? t('Tab protection on','Защита вкладки включена') : privacyView.textContent);
  const known = current.known;
  const pause = byId('pause');
  byId('scope').textContent = current.readError
    ? t('Filter status unavailable. Try refreshing.', 'Состояние фильтров неизвестно. Нажмите «Обновить».')
    : current.unverified
    ? t('The saved filters do not match the rules in this tab.', 'Фильтры вкладки не совпадают с сохранёнными настройками.')
    : current.paused ? t('Filters are paused in this tab. Reload the page to retry.', 'На этой вкладке фильтры выключены. Обновите страницу и попробуйте снова.') : scopeHelp;
  pause.hidden = !enabled && !current.paused && !current.unverified;
  pause.disabled = loading;
  pause.textContent = current.unverified ? t('Restore','Вернуть') : current.paused ? t('Resume','Вернуть') : t('Pause','Пауза');
  pause.title = current.paused || current.unverified ? t('Restore filters for this tab','Вернуть фильтры на этой вкладке') :
    t('Pause both filters here if the site stops working','Приостановить оба фильтра на этой вкладке, если сайт работает неправильно');
  shield.disabled = loading || uncertain || !!current.paused;
  alias.disabled = loading || uncertain || !!current.paused || (!known && !current.aliases);
  refresh.disabled = loading;
  byId('aliasHint').textContent = known > 0
    ? t('AdGuard matches for this site · ', 'Адресов сайта в списке AdGuard · ') + known
    : known === 0 ? t('No entries for this site in the local list.', 'Для этого сайта в списке нет адресов.')
    : loading ? t('Checking the local list…','Сверяем с локальным списком…')
    : t('List unavailable. Try refreshing.', 'Список недоступен. Нажмите «Обновить».');
  byId('summaryValue').textContent = loading ? '…' : uncertain ? t('Unverified','Нет данных') : current.paused ? t('Paused','На паузе') : !enabled ? t('Off','Выключено')
    : current.blocked == null ? t('Unavailable','Нет данных') : current.blocked.toLocaleString(ru?'ru':'en');
}

async function privacy(action) {
  if (loading) return;
  const message = action === 'clear' ? {id,origin,action:'filter',external:false,aliases:false}
    : {id,origin,action,external:shield.checked,aliases:alias.checked};
  loading = true;
  drawProtection();
  try {
    const response = await api.runtime.sendMessage(message);
    if (response?.error || typeof response?.state?.external !== 'boolean' || typeof response.state.aliases !== 'boolean') throw Error('filter');
    current = response.state;
    if (privacyOpen) notice('');
  } catch {
    current = {readError:true,external:false,aliases:false};
    notice(t('Could not read or change protection here. Reopen this menu.', 'Не удалось проверить или изменить защиту. Откройте меню заново.'));
  } finally { loading = false; drawProtection(); }
}

function viewLink(result) {
  copy.disabled = !result;
  fallback.hidden = true;
  fallback.value = '';
  copy.textContent = result?.removed
    ? t('Copy clean link','Скопировать без меток')
    : t('Copy link','Скопировать ссылку');
  copyHint.textContent = !result
    ? t('This link may contain access credentials or a signature.', 'Ссылка может содержать ключ доступа или подпись.')
    : result.removed
    ? t('Tags to remove · ', 'Рекламных меток в ссылке · ') + result.removed
    : t('No known campaign tags found.', 'Знакомых рекламных меток нет.');
}
async function liveLink() {
  const tab = await api.tabs.get(id);
  if (!tab.active || !tab.url || new URL(tab.url).origin !== origin) return null;
  return cleanLink(tab.url);
}
copy.addEventListener('click',async () => {
  const result = await liveLink().catch(()=>null);
  viewLink(result);
  if (!result) return;
  try {
    await navigator.clipboard.writeText(result.text);
    copyHint.textContent = result.removed
      ? t('Copied without tracking tags', 'Ссылка скопирована без меток')
      : t('Copied','Скопировано');
  } catch {
    fallback.value = result.text;
    fallback.hidden = false;
    fallback.focus();
    fallback.select();
    copyHint.textContent = t('Copy the selected link with ', 'Скопируйте выделенную ссылку через ') + (navigator.platform.startsWith('Mac') ? '⌘C' : 'Ctrl+C');
  }
});
fallback.addEventListener('click',()=>fallback.select());
byId('pause').addEventListener('click',()=>privacy(current.paused||current.unverified?'resume':'pause'));
byId('clearFilters').addEventListener('click',()=>privacy('clear'));
shield.addEventListener('change',()=>privacy('filter'));
alias.addEventListener('change',()=>privacy('filter'));
refresh.addEventListener('click',()=>privacy('stats'));
function selectView(on) {
  privacyOpen = on;
  if (!on) verifyPageZone();
  byId('timePanel').hidden = on;
  byId('protection').hidden = !on;
  reset.hidden = on || !state;
  timeView.setAttribute('aria-pressed',String(!on));
  privacyView.setAttribute('aria-pressed',String(on));
  notice(!on && state?.offline ? messages[state.reason] || messages.offline : '');
  if (on) {
    privacy('stats');
    copy.disabled = true;
    liveLink().then(viewLink,()=>viewLink(null));
  }
}
byId('views').addEventListener('keydown', event => {
  if (!['ArrowLeft','ArrowRight','Home','End'].includes(event.key)) return;
  event.preventDefault();
  const next = event.key === 'Home' ? false : event.key === 'End' ? true : !privacyOpen;
  selectView(next);
  (next ? privacyView : timeView).focus();
});
timeView.addEventListener('click',()=>selectView(false));
privacyView.addEventListener('click',()=>selectView(true));
function notice(message) {
  byId('status').textContent = message || '';
  byId('status').hidden = !message;
}
let checkSerial = 0;
async function verifyPageZone() {
  const seq = ++checkSerial, expected = state?.zone;
  const label = byId('zoneCheck');
  label.hidden = true;
  if (!expected || privacyOpen || state?.offline) return;
  let valid = false;
  try {
    const result = await api.scripting.executeScript({
      target: {tabId:id}, world:'MAIN', func: readPageZone, args: [origin]
    });
    valid = matchesPageZone(result[0]?.result, expected);
  } catch { /* No access after navigation, or execution denied. */ }
  if (seq !== checkSerial || privacyOpen) return;
  label.dataset.failed = String(!valid);
  label.textContent = !valid
    ? t('Could not verify the date, time and zone.', 'Не удалось проверить дату, время и пояс.')
    : ownZone === expected
      ? t('Page date, time and zone verified.', 'Дата, время и пояс страницы проверены.')
      : t('Page date and time verified. Workers may still see ', 'Дата и время страницы проверены. Фоновые процессы могут видеть пояс браузера · ') + ownZone + '.';
  if(valid && state?.route==='match')label.textContent=t('Routing rules match. ','Правила маршрутизации совпали. ')+label.textContent;
  label.hidden = false;
}
function tick() {
  const now = new Date(Date.now() + (state?.offset || 0));
  const options = {timeZone: state?.zone || undefined, hourCycle:'h23'};
  const locale = ru ? 'ru-RU' : 'en-GB';
  byId('clock').textContent = now.toLocaleTimeString(locale,options);
  const zone = state?.zone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  byId('detail').textContent = now.toLocaleDateString(locale,{...options,day:'numeric', month:'short',year:'numeric'}) + ' · ' + zone;
}
function localInput(date) {
  return new Date(+date - date.getTimezoneOffset()*60000).toISOString().slice(0,19);
}
function displayMode() {
  const manual = form.elements.mode.value === 'manual';
  const fixed = form.elements.mode.value === 'zone';
  zoneChoice.disabled=zoneChoice.hidden=!fixed;
  when.hidden = !manual;
  when.required = manual;
  when.disabled = !manual;
  byId('note').textContent = manual
    ? t('Only the date and time on this page change. The clock keeps running.', 'Меняет дату и время на странице. Часы продолжат идти. Часовой пояс останется системным.')
    : t('Check the IP seen by the time service every minute.', 'Раз в минуту определяем пояс по IP, который видит сервис времени.');
  if (!manual && !networkAllowed) {
    byId('note').textContent = t('Allow GeoJS and ipwho.is to check the time zone by IP every minute.', 'Разрешите GeoJS и ipwho.is проверять пояс по IP раз в минуту.');
  }
  if(fixed) byId('note').textContent=t('Use the selected time zone here without an IP lookup.','Установить пояс для этой вкладки без обращения к сервисам IP.');
  byId('routeChoice').hidden = manual || fixed || !canVerify;
  if (!manual && !fixed && canVerify && routeCheck.checked) {
    byId('note').textContent=t('Shifrus checks local network settings first. GeoJS or ipwho.is sees your IP on refresh and each minute.','Сначала Shifrus проверит настройки сети на устройстве. GeoJS или ipwho.is видит IP при загрузке и раз в минуту.');
  } else if(!manual && !fixed) byId('note').textContent+=' '+t('With split routing, this site can have a different IP.','При раздельном туннеле у сайта может быть другой IP.');
  apply.textContent = manual||fixed ? t('Apply to this tab','Применить к вкладке') :
    networkAllowed ? t('Check and apply','Определить и применить') : t('Allow and apply','Разрешить и применить');
}
function render() {
  reset.hidden = privacyOpen || !state;
  when.value = localInput(new Date(Date.now() + (state?.offset || 0)));
  displayMode();
  tick();
  verifyPageZone();
  clearInterval(timer);
  timer = setInterval(tick, 1000);
  notice(state?.offline ? messages[state.reason] || messages.offline : '');
}
async function request(action, whenValue) {
  const response = await api.runtime.sendMessage({id, origin, action, when:whenValue,verify:action==='vpn' && canVerify && routeCheck.checked,zone:action==='zone'?zoneChoice.value:undefined});
  if (!response || response.error) throw new Error(response?.error || 'page');
  state = response.state;
}
async function run(action) {
  if (tools.disabled) return;
  const manual = action === 'manual';
  let whenValue;
  if (manual) {
    whenValue = new Date(when.value).getTime();
    if (!Number.isFinite(whenValue) || localInput(new Date(whenValue)) !== (when.value.length === 16 ? when.value + ':00' : when.value)) {
      notice(messages.invalid);
      return;
    }
  }
  tools.disabled = reset.disabled = true;
  ++checkSerial;
  byId('zoneCheck').hidden = true;
  notice('');
  apply.textContent = t('Applying…','Применяем…');
  try {
    // Firefox requires the gesture in the extension document itself.
    if (action === 'vpn' && api.runtime.getBrowserInfo) {
      const grants=clockAccess(true, canVerify && routeCheck.checked);
      if (!await api.permissions.request(grants).catch(()=>false)) throw Error('permission');
    }
    await request(action,whenValue);
    if (action === 'vpn') networkAllowed = true;
    render();
  } catch (e) {
    // Rollback can clear session storage while the form is busy and its
    // change listener is paused. Never leave the previous check visible.
    try { await request('read'); } catch { state = null; }
    reset.hidden = privacyOpen || !state;
    tick();
    verifyPageZone();
    displayMode();
    notice(e.message === 'offline' && state?.mode === 'manual'
      ? t('Time zone unavailable. Manual time is unchanged.', 'Пояс недоступен. Ручная настройка осталась в силе.')
      : messages[e.message] || messages.page);
  } finally { tools.disabled = reset.disabled = false; }
}
form.addEventListener('change', e => {
  if (e.target.name === 'mode') { notice(''); displayMode(); }
});
form.addEventListener('submit', e => { e.preventDefault(); run(form.elements.mode.value); });
reset.addEventListener('click', () => run('reset'));

// Reflect a background region change without overwriting an unfinished date.
api.storage.onChanged.addListener((changes, area) => {
  const change = changes['clock:' + id];
  if (!change || area !== 'session' || tools.disabled) return;
  state = change.newValue || null;
  reset.hidden = privacyOpen || !state;
  tick();
  verifyPageZone();
  if (!privacyOpen) notice(state?.offline ? messages[state.reason] || messages.offline : '');
});

try {
  const [tab] = await api.tabs.query({active:true, currentWindow:true});
  const url = new URL(tab.url);
  if (!['https:','http:'].includes(url.protocol)) throw new Error('page');
  id = tab.id;
  origin = url.origin;
  byId('host').textContent = url.host;
  byId('host').title = url.host;
  networkAllowed = await api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo));
  if(api.runtime.getBrowserInfo && api.runtime.getPlatformInfo) {
    canVerify = ['win','mac'].includes((await api.runtime.getPlatformInfo().catch(()=>null))?.os);
  }
  await request('read');
  // A desktop connection does not authorize sharing a tab's hostname.
  routeCheck.checked=canVerify && state?.mode==='vpn' && !!state.verify;
  if (state) form.elements.mode.value = state.mode;
  if(state?.mode==='zone')zoneChoice.value=state.zone;
  tools.disabled = false;
  render();
  if (url.hostname.includes(':')) byId('filters').hidden = true;
  else await privacy('privacy');
  byId('views').hidden = false;
} catch {
  byId('host').textContent = 'Shifrus';
  form.hidden = true;
  notice(messages.page);
  tick();
}
