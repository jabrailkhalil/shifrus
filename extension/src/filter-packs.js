// Reuse the engine's dashboard API. There is no second subscription store.
export function filterPacks(api,t) {
  const firefox=!!api.runtime.getBrowserInfo;
  const packs=[
    [firefox?'RUS-0':'rus-0',t('Russian-language ads','Реклама на русскоязычных сайтах'),'RU AdList'],
    [firefox?'RUS-1':'rus-1',t('Analytics counters','Счётчики посещений'),'RU AdList · Counters'],
    [firefox?'adguard-popup-overlays':'annoyances-overlays',t('Overlay banners','Всплывающие баннеры'),firefox?'AdGuard':'EasyList / uBO'],
    ['adguard-spyware-url',t('Link tracking parameters','Метки слежения в ссылках'),'AdGuard / uBO']
  ];
  const send=msg=>api.runtime.sendMessage(firefox ? {channel:'dashboard',msg} : msg);
  async function read() {
    if(!firefox){
      const ids=await send({what:'getEnabledRulesets'});
      if(!Array.isArray(ids)) throw Error('lists');
      return {selected:new Set(ids),loaded:new Set(ids)};
    }
    const {available,current}=await send({what:'getLists'});
    if(!available || !current || !packs.every(([key])=>available[key]))throw Error('lists');
    const selected=new Set(Object.keys(available).filter(k=>!available[k].off));
    const loaded=new Set([...selected].filter(k=>current[k]?.entryCount>0 && !current[k].off));
    return {selected,loaded};
  }
  async function change(id,enable){
    if(!packs.some(([key])=>id===key))throw Error('list');
    const {selected}=await read();
    if(enable) selected.add(id);
    else selected.delete(id);
    if(firefox){
      await send({what:'applyFilterListSelection',toSelect:[...selected]});
      await send({what:'reloadAllFilters'});
    }else{
      await send({what:'applyRulesets',enabledRulesets:[...selected]});
    }
    const after=await read();
    if(after.selected.has(id)!==enable)throw Error('unconfirmed');
    return after;
  }
  return {packs,read,change};
}

export function mountPacks(api,t,frame){
  const {packs,read,change}=filterPacks(api,t);
  const panel=document.createElement('details');
  panel.id='filterPacks';
  const add=(tag,parent,text='')=>{
    const node=document.createElement(tag);
    node.textContent=text;
    parent.append(node);
    return node;
  };
  add('summary',panel,t('Extra filters · all sites','Ещё фильтры · все сайты'));
  add('p',panel,api.runtime.getBrowserInfo ?
    t('Firefox downloads selected lists. If a site breaks, untick the list and reload.',
      'Firefox загрузит выбранные списки. Если сайт работает неправильно, снимите галочку и обновите страницу.') :
    t('If a site breaks, untick the list and reload.','Если сайт работает неправильно, снимите галочку и обновите страницу.'));
  const rows=packs.map(([id,name,source])=>{
    const label=add('label',panel);
    label.className='filter';
    const box=add('input',label);
    box.type='checkbox';
    box.id='pack-'+id;
    box.disabled=true;
    const detail=add('small',add('span',label,name),source);
    box.addEventListener('change',()=>sync(id,box.checked));
    return {box,id,source,detail};
  });
  const status=add('p',panel);
  status.setAttribute('role','status');
  let busy=false;
  async function sync(id,enable){
    if(busy)return;
    busy=true;
    for(const {box} of rows)box.disabled=true;
    status.textContent=id?t('Applying…','Применяем…'):t('Checking…','Проверяем…');
    try {
      const {selected,loaded}=await (id?change(id,enable):read());
      for(const row of rows){
        row.box.indeterminate=false;
        row.box.checked=selected.has(row.id);
        row.box.disabled=false;
        row.detail.textContent=row.source+(row.box.checked&&!loaded.has(row.id)?
          t(' · not loaded',' · не загружен'):'');
      }
      status.textContent=id && (!enable||loaded.has(id)) ?
        t('Reload open sites to apply.','Обновите открытые сайты.'):'';
    }catch{
      for(const {box} of rows)box.indeterminate=true;
      status.textContent=t('Could not verify. Reopen this section.','Не удалось проверить. Откройте раздел заново.');
    }finally{
      busy=false;
    }
  }
  panel.addEventListener('toggle',()=>{if(panel.open)sync();});
  frame.before(panel);
}
