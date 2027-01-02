const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
import {runConnectionCheck} from './connection-check.js';
import {supportsProfileClock} from './vpn-clock.js';
import {cleanLink} from './clean-link.js';
import {counts} from './ad-counts.js';
import {clockAccess, clockGrants, hasClockGrants, readPageZone, matchesPageZone} from './region.js';

const byId = id => document.getElementById(id);
const ru = api.i18n.getUILanguage().startsWith('ru');
const t = (en, russian) => ru ? russian : en;
document.documentElement.lang = ru ? 'ru' : 'en';
// Available on internal Firefox pages too. The desktop connection does not
// need a tab ID, an origin or permission to view a website.
const bridgePlatform=(await api.runtime.getPlatformInfo?.().catch(()=>null))?.os;
const optionalBridge=api.runtime.getManifest?.().optional_permissions?.includes('nativeMessaging') &&
  ['win','mac'].includes(bridgePlatform);
if (api.runtime.getBrowserInfo || optionalBridge) {
  const box = byId('desktopShield'), retry = byId('desktopRetry');
  const labels = {
    connecting: [t('Checking the shield…','Проверяем щит…'), ''],
    on: [t('Firefox shield on','Щит Firefox включён'),
      t('The Shifrus desktop shield is connected.','Подключён щит приложения Шифрус.')],
    off: [t('Firefox shield off','Щит Firefox выключен'),
      t('Firefox uses your own settings.','Действуют ваши настройки Firefox.')],
    offline: [t('Standalone mode','Автономный режим'),
      t('Time and tab protection work without the app.','Время и защита вкладки работают без приложения.')],
    blocked: [t('Check Firefox settings','Щит не включён'),
      t('Your settings or another extension may have priority.','Проверьте настройки Firefox и другие расширения.')],
    restore: [t('Could not restore','Сброс не удался'),
      t('Check Firefox privacy settings.','Проверьте настройки приватности Firefox.')]
  };
  if(optionalBridge){
    labels.on=[t('Desktop shield active','Щит приложения включён'),''];
    labels.off=[t('Connected · Desktop shield off','Подключено · Щит приложения выключен'),''];
    labels.offline[1]=t('Connect this browser in the Shifrus app first.','Сначала подключите этот браузер в приложении Шифрус.');
    labels.blocked=labels.restore=[t('Check extension settings','Проверьте настройки расширения'),''];
  }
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
        hint = t('Only known third-party trackers are filtered. Cookie settings are unchanged.',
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
      if(action==='desktopReconnect' && optionalBridge &&
        !await api.permissions.request({permissions:['nativeMessaging']}))throw Error('permission');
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
const repeatIP=byId('repeatIP');
byId('repeatText').textContent=t('Check again every minute','Повторять раз в минуту');
repeatIP.addEventListener('change',()=>{notice('');displayMode()});
byId('routeText').textContent=t('Send this hostname to Shifrus on this computer for a route check','Передать домен в Shifrus на этом компьютере для проверки маршрута');
routeCheck.addEventListener('change',()=>{notice('');displayMode()});
const reset = byId('reset'), apply = byId('apply');
byId('vpn').textContent = t('By IP','По IP');
byId('zoneLabel').textContent = t('Time zone','Часовой пояс');
const zoneChoice=byId('zone');
const ownZone=Intl.DateTimeFormat().resolvedOptions().timeZone;
const zones=new Set([ownZone,'UTC',...(Intl.supportedValuesOf?.('timeZone')||[])]);
for(const name of zones){
  if(name&&(name==='UTC'||name.includes('/')))zoneChoice.add(new Option(name.replaceAll('_',' '),name));
}
function chooseFixedZone(zone) {
  // Some valid provider identifiers (e.g. Etc/GMT+3) aren't in the picker.
  if (!zones.has(zone)) {
    zones.add(zone);
    zoneChoice.add(new Option(zone.replaceAll('_',' '),zone));
  }
  form.elements.mode.value='zone';
  zoneChoice.value=zone;
}
byId('manual').textContent = t('Date and time','Дата и время');
when.setAttribute('aria-label',byId('manual').textContent);
reset.textContent = t('Reset clock','Сбросить время');
const shield = byId('shield'), alias = byId('alias'), refresh = byId('updateStats');
const privacyView = byId('privacyView'), timeView = byId('timeView');
const copy = byId('copyLink'), copyHint = byId('copyHint'), fallback = byId('copyFallback');
let current = {external:false, aliases:false};
let id, origin, state, timer, networkAllowed = false;
let autoState={},privateTab=false;
const displayZone=()=>state ? state.zone : privateTab ? null : autoState.zone;
const autoVpn=byId('autoVpn'),vpnRefresh=byId('vpnRefresh'),vpnStatus=byId('vpnStatus');
const useProfile=byId('useProfile');
const pickRegion=byId('pickRegion'),regionEditor=byId('regionEditor'),profileZone=byId('profileZone'),saveRegion=byId('saveRegion');
profileZone.setAttribute('aria-label',t('Time zone for regular tabs','Часовой пояс обычных вкладок'));
saveRegion.textContent=t('Apply','Применить');
function editRegion(open){
  regionEditor.hidden=!open;
  pickRegion.setAttribute('aria-expanded',String(open));
  pickRegion.textContent=open?t('Cancel','Отмена'):t('Choose region manually','Выбрать регион вручную');
  if(!open)return;
  if(!profileZone.options?.length){
    const cities=Array.from(zones).filter(v=>v==='UTC'||v?.includes('/'));
    for(const zone of cities)profileZone.add(new Option(zone.replaceAll('_',' '),zone));
  }
  profileZone.value=autoState.zone||ownZone;
  if(!profileZone.value)profileZone.value='UTC';
  if(pickRegion.matches?.(':focus-visible'))profileZone.focus?.();
}
editRegion(false);
pickRegion.addEventListener('click',()=>editRegion(regionEditor.hidden));
saveRegion.addEventListener('click',()=>vpnUpdate('vpnManual'));
useProfile.textContent=t('Use IP time in this tab','Вернуть время по IP в этой вкладке');
useProfile.addEventListener('click',()=>run('reset'));
let zoneEdited=false;
zoneChoice.addEventListener('change',()=>{zoneEdited=true;});
function showVpnSource(){
  const {enabled,zone,manual}=autoState;
  if(!zoneEdited && !state && !privateTab && form.elements.mode.value==='zone'){
    if(enabled && zone)chooseFixedZone(zone);
    else zoneChoice.value=ownZone;
  }
  useProfile.hidden=!enabled || !zone || !state || privateTab;
  useProfile.textContent=manual?t('Use profile time in this tab','Вернуть время профиля в этой вкладке'):t('Use IP time in this tab','Вернуть время по IP в этой вкладке');
  vpnRefresh.textContent=manual?t('Reset','Сбросить'):t('Check now','Обновить');
  byId('vpnHint').textContent=manual?t('Manual time zone for regular tabs. Automatic checks are off.','Ручной пояс обычных вкладок. Автопроверка выключена.'):
    t('GeoJS or ipwho.is sees your IP every minute when on. Site routes may differ.',
      'При автовыборе GeoJS или ipwho.is видит IP раз в минуту. У сайта может быть другой маршрут.');
  vpnStatus.dataset.error=String(enabled && !manual && (!zone || zone===ownZone));
  if(!enabled){vpnStatus.textContent='';return;}
  const reason=privateTab ? t('Private tabs are excluded.','Приватные вкладки исключены.') :
    id==null ? t('Open a website to check its clock.','Для проверки времени откройте сайт.') :
    state ? t('This tab has its own setting.','У этой вкладки своя настройка.') :
    '';
  const uncertain=!manual && (!zone || zone===ownZone);
  vpnStatus.textContent=[zone && (manual?t('Selected · ','Выбрано · '):t('Detected by IP · ','По IP · '))+zone,
    uncertain && t('Could not confirm your VPN region.','Не удалось подтвердить регион VPN.'),reason].filter(Boolean).join('\n');
}
async function vpnUpdate(action){
  const enable=autoVpn.checked;
  autoVpn.disabled=vpnRefresh.disabled=pickRegion.disabled=saveRegion.disabled=true;
  try{
    if(action==='vpnSet' && enable && api.runtime.getBrowserInfo &&
      !await api.permissions.request({data_collection:['locationInfo']}))throw Error('permission');
    const reply=await api.runtime.sendMessage(action==='vpnManual'?{action,zone:profileZone.value}:{action,enabled:enable});
    if(typeof reply?.state?.enabled!=='boolean')throw Error('permission');
    autoState=reply.state;
    if(action!=='vpnStatus')editRegion(false);
    showVpnSource();
    vpnRefresh.hidden=!autoState.enabled;
    showNetworkControls();
    if(id!=null){tick();verifyPageZone()}
  }catch{
    vpnStatus.dataset.error='true';
    vpnStatus.textContent=action==='vpnManual'?t('Could not save this region. Try again.','Не удалось сохранить регион. Попробуйте ещё раз.'):messages.permission;
  }finally{
    autoVpn.checked=!!autoState.enabled&&!autoState.manual;
    autoVpn.disabled=vpnRefresh.disabled=pickRegion.disabled=saveRegion.disabled=false;
  }
}
let partialAccess=false, withdrawing=false;
const stopNetwork=byId('stopNetwork'), stopHint=byId('stopHint');
stopNetwork.textContent=t('Turn off IP checks in all tabs','Отключить проверку IP во всех вкладках');
stopHint.textContent=t('Removes time service permissions. Manual clocks and filters stay on.',
  'Отзовёт разрешения для определения пояса. Ручное время и фильтры сохранятся.');
function showNetworkControls(){
  const relevant=(autoState.enabled&&!autoState.manual)||networkAllowed||partialAccess||state?.mode==='vpn'||withdrawing;
  stopNetwork.hidden=stopHint.hidden=!relevant||(privacyOpen&&!timeView.hidden);
  stopNetwork.disabled=withdrawing;
}
async function checkNetworkAccess(){
  try {networkAllowed=await api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo));}
  catch {networkAllowed=false;}
  try {partialAccess=hasClockGrants(await clockGrants(api));}
  catch {partialAccess=networkAllowed;}
  showNetworkControls();
}
stopNetwork.addEventListener('click',async()=>{
  if(withdrawing||stopNetwork.hidden)return;
  withdrawing=true;
  showNetworkControls();
  const wasDisabled=tools.disabled;
  tools.disabled=reset.disabled=true;
  notice('');
  try {
    // Permission withdrawal is profile-wide. It needs no tab identifier or URL.
    const reply=await api.runtime.sendMessage({action:'stopNetworkClock'});
    repeatIP.checked=false;
    routeCheck.checked=false;
    await checkNetworkAccess();
    if(state?.mode==='vpn'){
      try {await request('read');} catch {state=null;}
    }
    if(supportsProfileClock(api))await vpnUpdate('vpnStatus');
    if(id!=null)render();
    if(!reply?.stopped||networkAllowed||partialAccess||state?.mode==='vpn')throw Error('permission');
    notice(t('IP checks off. Reload pages if their clocks still differ.',
      'Проверка IP выключена. Если время не вернулось, обновите страницы.'));
  } catch {
    partialAccess=true;
    notice(t('Could not confirm removal. Check extension permissions and reload affected tabs.',
      'Не удалось подтвердить отключение. Проверьте разрешения расширения и обновите вкладки.'));
  } finally {
    withdrawing=false;
    tools.disabled=reset.disabled=wasDisabled;
    showNetworkControls();
  }
});
let privacyOpen = false, loading = false;
byId('views').setAttribute('aria-label',t('Sections','Разделы'));
timeView.textContent = t('Time','Время');
privacyView.textContent = t('Tab privacy','Защита вкладки');
byId('shieldLabel').textContent = t('Third-party trackers','Сторонние трекеры');
byId('hint').textContent = t('Filter requests to ad and analytics domains on the AdAway list.', 'Блокировать запросы к рекламным и аналитическим доменам из списка AdAway.');
byId('aliasLabel').textContent = t('Tracking subdomains','Трекеры на поддоменах');
byId('summaryLabel').textContent = t('Blocks since the last change','Срабатывания после настройки');
const scopeHelp = t('This tab only. The browser shield and ad filters work separately.', 'Только для этой вкладки. Общий щит и фильтры рекламы работают отдельно.');
refresh.textContent = t('Refresh','Обновить');
fallback.setAttribute('aria-label',t('Link to copy','Ссылка для копирования'));

function drawProtection() {
  if (!loading) {
    shield.checked = current.external;
    alias.checked = current.aliases;
  }
  const uncertain = !!current.unverified || !!current.readError;
  const enabled = !uncertain && !loading && (current.external || current.aliases);
  const clear = byId('clearFilters');
  clear.hidden = !uncertain && !current.paused;
  clear.disabled = loading;
  clear.textContent = t('Remove tab filters','Снять фильтры вкладки');
  privacyView.classList.toggle('enabled', enabled);
  privacyView.setAttribute('aria-label',enabled ? t('Tab protection on','Защита вкладки включена') : privacyView.textContent);
  const known = current.known;
  const pause = byId('pause');
  byId('scope').textContent = current.readError
    ? t('Filter status unavailable. Try refreshing.', 'Состояние фильтров неизвестно. Нажмите «Обновить».')
    : current.unverified
    ? t('The saved filters do not match the rules in this tab.', 'Фильтры вкладки не совпадают с сохранёнными настройками.')
    : current.paused ? t('Tab filters paused. Resume or remove them.', 'Фильтры на паузе. Верните их или снимите совсем.') : scopeHelp;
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

byId('fpTitle').textContent=t('Fingerprint protection','Цифровой отпечаток');
byId('fpScope').textContent=t('All sites','Все сайты');
byId('fpScriptLabel').textContent=t('Block known scripts','Блокировать известные скрипты');
byId('fpScriptHint').textContent=t(
  'Filters third-party FingerprintJS and Sift requests until browser restart. Reload open tabs. Embedded code can still read Canvas and WebGL.',
  'Фильтрует сторонние запросы FingerprintJS и Sift до перезапуска браузера. Обновите вкладки. Встроенный код сайта по-прежнему может читать Canvas и WebGL.');

function bindFingerprint(input,status,control) {
  let busy=false;
  async function update(desired) {
    if (busy) return;
    busy=true;
    input.disabled=true;
    try {
      const response=await api.runtime.sendMessage({action:'fingerprint',control,enabled:desired});
      if (typeof response?.state?.active!=='boolean') throw Error('unverified');
      const {active,locked,covered}=response.state;
      input.indeterminate=false;
      input.checked=active;
      input.disabled=!!locked;
      status.hidden=!locked;
      status.dataset.error='false';
      status.textContent=covered ? t('Managed by the shield.','Управляется щитом.') :
        locked ? t('Managed outside Shifrus.','Настройкой управляет браузер или другое расширение.') : '';
    } catch {
      input.indeterminate=true;
      status.hidden=false;
      status.dataset.error='true';
      status.textContent=t('Could not verify. Reopen this section.','Не удалось проверить. Откройте раздел заново.');
    } finally { busy=false; }
  }
  input.addEventListener('change',()=>update(input.checked));
  return ()=>update();
}
const readScripts=bindFingerprint(byId('fpScripts'),byId('fpScriptStatus'),'scripts');
const resistance=api.privacy?.websites?.resistFingerprinting;
let readNative;
if (resistance) {
  byId('fpNativeRow').hidden=false;
  byId('fpNativeLabel').textContent=t('Strict mode · Firefox','Строгий режим · Firefox');
  byId('fpNativeHint').textContent=t(
    'Optional. Can force light websites and UTC time. Stays on until you turn it off here.',
    'Может включить светлую тему на сайтах и время UTC. Действует до отключения здесь.');
  readNative=bindFingerprint(byId('fpNative'),byId('fpNativeStatus'),'native');
}
const fpPanel=byId('fingerprint');
function refreshFingerprint() {
  readScripts();
  readNative?.();
}
fpPanel.addEventListener('toggle',()=>{if (fpPanel.open) refreshFingerprint();});

const quick=byId('quickShield'), quickLabel=byId('quickLabel'), quickHint=byId('quickHint');
let quickState, quickBusy=false, quickPending=false;
async function updateQuick(enabled) {
  if (quickBusy) {quickPending=true;return;}
  quickBusy=quick.disabled=true;
  quickLabel.textContent=t('Checking protection…','Проверяем защиту…');
  const panel=byId('quickPanel');
  try {
    const request=enabled===undefined ? {action:'shieldStatus'} : {action:'shieldSet',enabled};
    const {state:s}=await api.runtime.sendMessage(request);
    if (!['local','desktop','active','ok'].every(k=>typeof s?.[k]==='boolean')) throw Error('status');
    quickState=s;
    const controlled=s.desktop&&!s.local;
    panel.dataset.mode=!s.ok?'error':s.active?'on':'off';
    quick.setAttribute('aria-pressed',s.ok?String(s.active):'mixed');
    quick.disabled=controlled;
    if (!s.ok) {
      quickLabel.textContent=controlled ? t('Check desktop shield','Проверьте щит приложения') :
        s.local ? t('Turn shield off','Выключить щит') : t('Retry restore','Повторить сброс');
      quickHint.textContent=t('Could not confirm all settings. Check browser policies and other extensions.',
        'Не все настройки подтверждены. Проверьте ограничения браузера и другие расширения.');
    } else if (controlled) {
      quickLabel.textContent=t('Desktop shield on','Включён щит приложения');
      quickHint.textContent=t('Turn off in the Shifrus app. Reload open sites to apply changes.',
        'Отключается в приложении Шифрус. Обновите открытые страницы.');
    } else if (s.active) {
      quickLabel.textContent=t('Browser shield on','Щит браузера включён');
      quickHint.textContent=s.desktop ? t('The desktop app also protects this profile. Turning off here keeps its shield on.',
        'Этот профиль также защищён щитом приложения. Он останется включённым.') :
        t('All sites · Saved for this profile. Reload open pages.',
          'Все сайты · Выбор сохранён. Обновите открытые страницы.');
    } else {
      quickLabel.textContent=t('Turn on browser shield','Включить щит браузера');
      quickHint.textContent=resistance ?
        t('Limit trackers, cookies and fingerprinting across sites.',
          'Ограничить трекеры, cookie и сбор отпечатка на всех сайтах.') :
        t('Block known third-party trackers and fingerprinting scripts across sites, even after restart.',
          'Фильтровать трекеры и скрипты сбора отпечатка на всех сайтах, в том числе после перезапуска.');
    }
    if(s.ok&&s.active&&api.runtime.getManifest?.().content_scripts?.some(c=>c.js?.some(path=>path==='clickfix.js'||path.endsWith('/clickfix.js'))))
      quickHint.textContent+=t(' Fake CAPTCHA warnings on.',' Включены предупреждения о поддельной CAPTCHA.');
  } catch {
    quickState=undefined;
    panel.dataset.mode='error';
    quick.setAttribute('aria-pressed','mixed');
    quickLabel.textContent=t('Check again','Проверить ещё раз');
    quickHint.textContent=t('Protection status unknown.','Статус защиты неизвестен.');
    quick.disabled=false;
  } finally {
    quickBusy=false;
    if (!byId('protection').hidden) refreshFingerprint();
    if (quickPending) {quickPending=false;updateQuick();}
  }
}
quick.addEventListener('click',()=>updateQuick(quickState ? quickState.ok && !quickState.local : undefined));
api.storage.onChanged.addListener((changes,area)=>{
  if ((area==='session' && changes.desktopShield) || (area==='local' && changes.shifrusBrowserShield)) updateQuick();
});
updateQuick();

let shareGeneration=0;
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
  const generation=++shareGeneration;
  const result = await liveLink().catch(()=>null);
  if(generation!==shareGeneration||byId('protection').hidden)return;
  viewLink(result);
  if (!result) return;
  try {
    await navigator.clipboard.writeText(result.text);
    if(generation!==shareGeneration)return;
    copyHint.textContent = result.removed
      ? t('Copied without tracking tags', 'Ссылка скопирована без меток')
      : t('Copied','Скопировано');
  } catch {
    if(generation!==shareGeneration)return;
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
const adsView=byId('adsView'), master=byId('adEnabled'), site=byId('adSite');
const lists={easy:byId('adEasy'),ru:byId('adRu'),privacy:byId('adPrivacy'),away:byId('adAway')};
const retry=byId('adRetry'), clearPauses=byId('adClear');
let ads,changingAds=false;
adsView.textContent=t('AdBlock','Реклама');
byId('adTitle').textContent=t('Block ads','Блокировка рекламы');
byId('adSources').textContent=t('Sources','Источники');
byId('easyNote').textContent=t('International','Международный');
byId('ruNote').textContent=t('Russian-language sites','Русскоязычные сайты');
byId('privacyNote').textContent=t('Trackers and analytics','Трекеры и аналитика');
byId('awayNote').textContent=t('Ad networks and metrics','Рекламные сети и метрики');
for (const name of Object.keys(lists)) byId(name+'Size').textContent=counts[name].toLocaleString(ru?'ru':'en');
retry.textContent=t('Refresh','Обновить');
byId('adHelp').textContent=t('Reload after changes. Lists run locally, independently of tab protection.',
  'Обновите страницу. Списки работают локально и отдельно от защиты вкладки.');
function drawAds() {
  const ready=!!ads && !changingAds;
  const active=ready && ads.enabled && !ads.mismatch && !ads.paused;
  master.checked=!!ads?.enabled;
  master.disabled=!ready;
  adsView.classList.toggle('enabled',!!active);
  adsView.setAttribute('aria-label',active ? t('Ad blocking on','Блокировка рекламы включена') : adsView.textContent);
  byId('adCard').dataset.state=active?'active':'idle';
  byId('adStatus').textContent=changingAds ? t('Checking browser rules…','Проверяем правила браузера…')
    : !ads || ads.mismatch ? t('Settings could not be confirmed.','Не удалось подтвердить настройки.')
    : !ads.enabled ? t('Turn on for all sites in this browser.','Включить на всех сайтах этого браузера.')
    : ads.paused ? t('Paused until browser restart for ','До перезапуска браузера на паузе для ')+ads.paused+t(' and subdomains.',' и поддоменов.')
    : ads.shared ? t('On. Pausing here would affect unrelated sites.','Включена. Пауза здесь затронула бы чужие сайты.')
    : ads.pauses ? t('On except for paused domains.','Включена, кроме доменов на паузе.')
    : t('On for all sites in this browser.','Включена на всех сайтах этого браузера.');
  site.hidden=!ads?.site || !ads.enabled;
  site.disabled=clearPauses.disabled=!ready;
  site.textContent=ads?.paused?t('Resume blocking','Возобновить блокировку'):t('Pause on this site','Пауза для этого сайта');
  site.title=t('This domain and its subdomains until browser restart','Для домена и поддоменов до перезапуска браузера');
  for (const [name,input] of Object.entries(lists)) {
    input.checked=!!ads?.sources.includes(name);
    input.disabled=!ready;
  }
  clearPauses.hidden=!ads?.pauses;
  clearPauses.textContent=t('Clear all pauses','Снять все паузы')+' ('+(ads?.pauses || 0)+')';
  retry.hidden=changingAds || (!!ads && !ads.mismatch && byId('adError').hidden);
}
async function updateAds(action='adsRead',extra={}) {
  if (changingAds) return;
  changingAds=true;
  const error=byId('adError');
  error.hidden=true;
  drawAds();
  async function send(command,fields) {
    const reply=await api.runtime.sendMessage({id,origin,action:command,...fields});
    if (reply?.error || typeof reply?.state?.enabled!=='boolean'||!Array.isArray(reply.state.sources)) throw Error('ads');
    return reply.state;
  }
  try { ads=await send(action,extra); }
  catch {
    ads=null;
    if (action!=='adsRead') try { ads=await send('adsRead'); } catch {}
    error.textContent=t('Check the browser rules and try again.','Не удалось выполнить действие. Проверьте правила и повторите попытку.');
    error.hidden=false;
  } finally { changingAds=false; drawAds(); }
}
master.addEventListener('change',()=>updateAds('adsSet',{enabled:master.checked,sources:ads.sources}));
for(const input of Object.values(lists)) input.addEventListener('change',()=>{
  const sources=Object.keys(lists).filter(s=>lists[s].checked);
  if (!sources.length) {
    drawAds();
    byId('adError').textContent=t('Keep one source or switch off AdBlock.','Оставьте один источник или выключите блокировку.');
    byId('adError').hidden=false;
    return;
  }
  updateAds('adsSet',{enabled:ads.enabled,sources});
});
site.addEventListener('click',()=>updateAds('adsSite',{pause:!ads.paused,parent:ads.paused}));
clearPauses.addEventListener('click',()=>updateAds('adsClear'));
retry.addEventListener('click',()=>updateAds());
function selectView(on,showAds=false) {
  const generation=++shareGeneration;
  fallback.value='';
  fallback.hidden=true;
  privacyOpen = on || showAds;
  showNetworkControls();
  if (!privacyOpen) verifyPageZone();
  byId('adsPanel').hidden=!showAds;
  adsView.setAttribute('aria-pressed',String(showAds));
  if (showAds) updateAds();
  byId('timePanel').hidden = privacyOpen;
  byId('protection').hidden = !on;
  reset.hidden = privacyOpen || !state;
  timeView.setAttribute('aria-pressed',String(!privacyOpen));
  privacyView.setAttribute('aria-pressed',String(on));
  notice(!privacyOpen && state?.offline ? messages[state.reason] || messages.offline : '');
  if (on) {
    refreshFingerprint();
    if (id==null) return;
    privacy('stats');
    copy.disabled = true;
    liveLink().catch(()=>null).then(result=>{
      if (generation===shareGeneration) viewLink(result);
    });
  }
}
byId('views').addEventListener('keydown', event => {
  if (!['ArrowLeft','ArrowRight','Home','End'].includes(event.key)) return;
  event.preventDefault();
  const tabs=[timeView,privacyView,adsView].filter(tab=>!tab.hidden);
  const i=tabs.indexOf(event.target);
  const next=event.key==='Home'?0:event.key==='End'?tabs.length-1:
    (i+tabs.length+(event.key==='ArrowRight'?1:-1))%tabs.length;
  tabs[next].click();
  tabs[next].focus();
});
timeView.addEventListener('click',()=>selectView(false));
privacyView.addEventListener('click',()=>selectView(true));
adsView.addEventListener('click',()=>selectView(false,true));
function notice(message) {
  byId('status').textContent = message || '';
  byId('status').hidden = !message;
}
let checkSerial = 0;
async function verifyPageZone() {
  const seq = ++checkSerial, expected = displayZone();
  const label = byId('zoneCheck');
  label.hidden = true;
  if (id==null || !expected || privacyOpen || state?.offline) return;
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
  if(valid && state?.route==='match')label.textContent=t('Time zone detected. Site and IP service routes match. ','Часовой пояс определён. Маршруты сайта и сервиса IP совпали. ')+label.textContent;
  label.hidden = false;
}
function tick() {
  const now = new Date(Date.now() + (state?.offset || 0));
  const options = {timeZone: displayZone() || undefined, hourCycle:'h23'};
  const locale = ru ? 'ru-RU' : 'en-GB';
  byId('clock').textContent = now.toLocaleTimeString(locale,options);
  const zone = displayZone() || Intl.DateTimeFormat().resolvedOptions().timeZone;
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
  byId('repeatChoice').hidden = manual || fixed;
  if (!manual && !fixed && canVerify && routeCheck.checked) {
    byId('note').textContent=t('Shifrus checks local network settings first. GeoJS or ipwho.is sees your IP on refresh and each minute.','Сначала Shifrus проверит настройки сети на устройстве. GeoJS или ipwho.is видит IP при загрузке и раз в минуту.');
  } else if(!manual && !fixed) byId('note').textContent+=' '+t('With split routing, this site can have a different IP.','При раздельном туннеле у сайта может быть другой IP.');
  if(!manual && !fixed && !repeatIP.checked) {
    byId('note').textContent=canVerify && routeCheck.checked
      ? t('One query to GeoJS or ipwho.is after a local route check. The service sees your IP.',
          'После проверки маршрута — один запрос к GeoJS или ipwho.is. Сервис увидит IP.')
      : t('GeoJS sees your IP once. This site may use a different VPN route.',
          'GeoJS увидит IP один раз. Сайт может идти через другой маршрут VPN.');
  }
  apply.textContent = manual||fixed ? t('Apply to this tab','Применить к вкладке') :
    !repeatIP.checked ? t('Check once and set zone','Определить один раз') :
    networkAllowed ? t('Check and apply','Определить и применить') : t('Allow and apply','Разрешить и применить');
}
function render() {
  showVpnSource();
  showNetworkControls();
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
  const response = await api.runtime.sendMessage({id, origin, action, when:whenValue,
    verify:action==='vpn' && canVerify && routeCheck.checked,
    ...(action==='vpn'?{repeat:repeatIP.checked===true}:{}),
    zone:action==='zone'?zoneChoice.value:undefined});
  if (!response || response.error) throw new Error(response?.error || 'page');
  state = response.state;
}
async function run(action) {
  if (tools.disabled || withdrawing) return;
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
  stopNetwork.disabled=true;
  ++checkSerial;
  byId('zoneCheck').hidden = true;
  notice('');
  apply.textContent = t('Applying…','Применяем…');
  try {
    // Firefox requires the gesture in the extension document itself.
    if (action === 'vpn' && api.runtime.getBrowserInfo) {
      const grants=clockAccess(true, canVerify && routeCheck.checked,!repeatIP.checked);
      if (!await api.permissions.request(grants).catch(()=>false)) throw Error('permission');
    }
    await request(action,whenValue);
    if(action==='reset'){
      zoneEdited=false;
      form.elements.mode.value='zone';
    }
    if (action === 'vpn') networkAllowed = true;
    if (action === 'vpn' && state?.mode==='zone') chooseFixedZone(state.zone);
    if (state?.mode!=='vpn') repeatIP.checked=routeCheck.checked=false;
    render();
    if (action==='vpn' && state?.mode==='zone') {
      notice(t('Time zone set. No further IP checks for this tab.',
        'Пояс установлен. Повторных проверок IP в этой вкладке не будет.'));
    }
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
  } finally {
    if(action==='vpn')await checkNetworkAccess();
    tools.disabled = reset.disabled = false;
    showNetworkControls();
  }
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
  showVpnSource();
  reset.hidden = privacyOpen || !state;
  tick();
  verifyPageZone();
  if (!privacyOpen) notice(state?.offline ? messages[state.reason] || messages.offline : '');
});

if(supportsProfileClock(api)){
  byId('vpnPanel').hidden=false;
  byId('networkTest').hidden=false;
  byId('testTitle').textContent=t('Check VPN · IP, DNS, WebRTC','Проверить VPN · IP, DNS, WebRTC');
  byId('testNotice').textContent=t(
    'One check via dnsleak.dev and Google STUN. They see your IP, possibly outside your VPN. DNS test records last 10 minutes. No browsing history is sent.',
    'Разовый тест через dnsleak.dev и Google STUN. Они увидят IP, возможно в обход VPN. Результаты DNS хранятся 10 минут. Историю не отправляем.');
  const test=byId('testNow'),output=byId('testReport');
  const testLabel=t('Run check','Запустить проверку');
  test.textContent=testLabel;
  let currentCheck;
  function cancelTest(){
    currentCheck?.abort();
    currentCheck=null;
    output.textContent='';
    output.hidden=true;
    test.disabled=false;test.textContent=testLabel;
  }
  byId('networkTest').addEventListener('toggle',()=>{if(!byId('networkTest').open)cancelTest()});
  window.addEventListener('pagehide',cancelTest);
  test.onclick=async()=>{
    const job=currentCheck=new AbortController();
    test.disabled=true;output.hidden=true;
    test.textContent=t('Checking…','Проверяем…');
    try{
      if(api.runtime.getBrowserInfo && !await api.permissions.request({data_collection:['locationInfo']}))throw Error('permission');
      if(job.signal.aborted)return;
      const {report,rtc,comparison}=await runConnectionCheck(job.signal);
      if(job.signal.aborted)return;
      const unknown=t('Not verified','Нет данных');
      const route={match:t('Observed addresses match. This does not prove VPN use.','Наблюдаемые IP совпали. Это не подтверждает работу VPN.'),
        different:t('Different addresses. Check the VPN route.','IP различаются. Проверьте маршрут VPN.'),
        incomplete:t('Different IP families. Comparison incomplete.','Разные версии IP. Сравнение неполное.'),
        unknown:t('No comparable WebRTC and HTTPS results.','Недостаточно данных для сравнения WebRTC и HTTPS.')};
      const dns=report?.status==='split'?t('Different resolver paths detected.','Обнаружены разные маршруты DNS.'):
        report?.status==='observed'?t('Compare the resolver with your VPN provider.','Сверьте оператора DNS с вашим VPN.'):
        t('DNS test inconclusive.','Проверка DNS не дала точного ответа.');
      output.dataset.warn=String(comparison==='different'||report?.status==='split');
      output.textContent=['HTTPS · '+(report?.web||unknown),'WebRTC · '+(rtc.join(', ')||unknown),route[comparison],
        'DNS · '+(report?.labels.join(', ')||unknown)+(report?' ('+report.count+'/'+report.total+')':''),dns].join('\n');
    }catch{output.textContent=t('Could not run this check. Check permissions.','Не удалось запустить проверку. Проверьте разрешения.')}
    finally{if(currentCheck===job){output.hidden=false;test.disabled=false;test.textContent=testLabel}}
  };
  byId('autoVpnLabel').textContent=t('Auto by IP · regular tabs','Автовыбор по IP · обычные вкладки');
  autoVpn.addEventListener('change',()=>vpnUpdate('vpnSet'));
  vpnRefresh.addEventListener('click',()=>vpnUpdate(autoState.manual?'vpnSet':'vpnRefresh'));
  api.storage.onChanged.addListener((changes,area)=>{
    if(area==='session' && changes.vpnClockSample && !autoVpn.disabled)vpnUpdate('vpnStatus');
  });
  await vpnUpdate('vpnStatus');
}
await checkNetworkAccess();
try {
  const [tab] = await api.tabs.query({active:true, currentWindow:true});
  const url = new URL(tab.url);
  if (!['https:','http:'].includes(url.protocol)) throw new Error('page');
  privateTab=!!tab.incognito;
  id = tab.id;
  origin = url.origin;
  byId('host').textContent = url.host;
  byId('host').title = url.host;
  if((api.runtime.getBrowserInfo || optionalBridge) && api.runtime.getPlatformInfo) {
    canVerify = ['win','mac'].includes(bridgePlatform);
  }
  await request('read');
  // A desktop connection does not authorize sharing a tab's hostname.
  routeCheck.checked=canVerify && state?.mode==='vpn' && !!state.verify;
  if (state) form.elements.mode.value = state.mode;
  repeatIP.checked=state?.mode==='vpn';
  if(state?.mode==='zone')chooseFixedZone(state.zone);
  tools.disabled = false;
  render();
  if (url.hostname.includes(':')) byId('filters').hidden = true;
  else await privacy('privacy');
  byId('views').hidden = false;
  if (api.declarativeNetRequest?.getEnabledRulesets) updateAds();
} catch {
  byId('host').textContent = 'Shifrus';
  // Global settings remain accessible on internal pages without page access.
  id=origin=undefined;
  state=null;
  form.hidden=byId('filters').hidden=byId('sharing').hidden=true;
  byId('clock').hidden=byId('detail').hidden=true;
  timeView.hidden=!supportsProfileClock(api);
  privacyView.textContent=t('Privacy','Защита');
  byId('views').hidden=false;
  showVpnSource();
  selectView(timeView.hidden);
}
