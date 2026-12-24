// These expressions run in the appservice context selected by the existing bridge.
export function routesExpression(): string {
  return `(() => {
    const config = globalThis.__wxConfig || {};
    const normalize = value => String(typeof value === 'string' ? value : value?.path || value?.pagePath || '').replace(/^\\/+/, '').replace(/\\.(?:html|js)$/, '');
    const pages = (Array.isArray(config.pages) ? config.pages : []).map(normalize).filter(Boolean);
    const subpackages = config.subPackages || config.subpackages || [];
    for (const sub of Array.isArray(subpackages) ? subpackages : Object.values(subpackages)) {
      const root = String(sub.root || '').replace(/^\\/+|\\/+$/g, '');
      for (const page of sub.pages || []) pages.push([root, normalize(page)].filter(Boolean).join('/'));
    }
    const tabBarPages = (config.tabBar?.list || []).map(item => normalize(item.pagePath || item.url)).filter(Boolean);
    const stack = typeof getCurrentPages === 'function' ? getCurrentPages() : [];
    const current = stack[stack.length - 1];
    return { ok: true, pages: [...new Set(pages)], tabBarPages, currentRoute: current?.route || current?.__route__ || '',
      appInfo: { appId: config.appid || config.accountInfo?.appId || config.accountInfo?.appAccount?.appId || '', entry: config.entryPagePath || '', name: config.appname || config.accountInfo?.appAccount?.nickname || '' } };
  })()`;
}

export function navigateExpression(route: string): string {
  return `(async () => {
    const route = ${JSON.stringify(route)};
    const wxObj = globalThis.wx;
    if (!wxObj) throw new Error('wx not found in appservice');
    if (!route.trim() || /[\\x00-\\x1f]/.test(route)) return {ok:false,route,error:'Invalid route'};
    const path = route.replace(/^\\/+/, '').split('?')[0];
    const config = globalThis.__wxConfig || {};
    const tab = (config.tabBar?.list || []).some(item => String(item.pagePath || item.url || '').replace(/^\\/+/, '').replace(/\\.html$/, '') === path);
    const methods = tab ? ['switchTab'] : ['navigateTo', 'redirectTo', 'reLaunch'];
    const errors = [];
    for (const method of methods) {
      if (typeof wxObj[method] !== 'function') continue;
      const result = await new Promise(resolve => {
        const timer = setTimeout(() => resolve({ ok: false, timeout: true, error: method + ' timed out' }), 2500);
        const done = value => { clearTimeout(timer); resolve(value); };
        const guard = globalThis.__WMPF_MCP_ROUTE_GUARD__;
        const fn = guard?.enabled && guard.wrappers[method] === wxObj[method] ? guard.originals[method] : wxObj[method];
        try { fn.call(wxObj,{url: '/' + route.replace(/^\\/+/, ''), success: result => done({ok:true, result}), fail: error => done({ok:false,error:error?.errMsg || String(error)})}); }
        catch (error) { done({ok:false,error:String(error)}); }
      });
      if (result.ok) return { ok: true, route, method };
      errors.push(result.error);
      if (result.timeout) return {ok:false,route,errors,outcomeUnknown:true};
    }
    return { ok: false, route, errors };
  })()`;
}

export function navigationActionExpression(action: "back" | "refresh", delta = 1): string {
  return `(async () => {
    const pages = typeof getCurrentPages === 'function' ? getCurrentPages() : [];
    const current = pages[pages.length-1];
    const action = ${JSON.stringify(action)};
    if (!current) return {ok:false,error:'No current mini program page'};
    if (action === 'back' && pages.length <= ${delta}) return {ok:false,error:'Back delta exceeds page stack'};
    const route = current.route || current.__route__ || '';
    if (!route) return {ok:false,error:'Current page has no route'};
    const query = Object.entries(current.options || {}).filter(([,value])=>value !== undefined).map(([key,value])=>encodeURIComponent(key)+'='+encodeURIComponent(typeof value==='object'?JSON.stringify(value):String(value))).join('&');
    const options = action === 'back' ? {delta:${delta}} : {url:'/'+route.replace(/^\\/+/, '')+(query?'?'+query:'')};
    const wxObj = globalThis.wx;
    const method = action === 'back' ? 'navigateBack' : 'reLaunch';
    const guard = globalThis.__WMPF_MCP_ROUTE_GUARD__;
    const fn = guard?.enabled && guard.wrappers[method] === wxObj?.[method] ? guard.originals[method] : wxObj?.[method];
    if (typeof fn !== 'function') return {ok:false,error:method+' is unavailable'};
    return await new Promise(resolve=>{
      const timer=setTimeout(()=>resolve({ok:false,action,outcomeUnknown:true,error:method+' timed out'}),2500);
      const done=result=>{clearTimeout(timer);resolve(result);};
      try {fn.call(wxObj,{...options,success:()=>done({ok:true,action,route,method}),fail:error=>done({ok:false,action,error:error?.errMsg||String(error)})});}
      catch(error){done({ok:false,action,error:String(error)});}
    });
  })()`;
}

export function redirectGuardExpression(action: "enable" | "disable" | "status" | "clear", limit = 100): string {
  return `(() => {
    const action=${JSON.stringify(action)};
    const key='__WMPF_MCP_ROUTE_GUARD__';
    let state=globalThis[key];
    const guardedMethods=['redirectTo','reLaunch'];
    const snapshot=()=>{
      const methods=state?.version===2&&state.enabled&&state.wx===globalThis.wx?Object.keys(state.wrappers).filter(method=>state.wx[method]===state.wrappers[method]):[];
      const missingMethods=state?.enabled?guardedMethods.filter(method=>(typeof globalThis.wx?.[method]==='function'||typeof state.wrappers[method]==='function')&&!methods.includes(method)):[];
      return {ok:true,enabled:!!state?.enabled&&methods.length>0&&missingMethods.length===0,blocked:(state?.blocked||[]).slice(-${limit}),methods,missingMethods};
    };
    const restore=()=>{
      if(state){state.enabled=false;for(const method of Object.keys(state.wrappers))if(state.wx[method]===state.wrappers[method])state.wx[method]=state.originals[method];}
    };
    if(action==='status') return snapshot();
    if(action==='clear'){if(state)state.blocked.length=0;return snapshot();}
    if(action==='disable'){
      restore();
      return snapshot();
    }
    const wxObj=globalThis.wx;
    if(!wxObj)return {ok:false,error:'wx is unavailable'};
    if(!guardedMethods.some(method=>typeof wxObj[method]==='function'))return {ok:false,error:'wx redirect APIs are unavailable'};
    if(state?.wx!==wxObj||state?.version!==2){
      restore();
      state={version:2,wx:wxObj,enabled:false,originals:{},wrappers:{},blocked:state?.blocked||[]};
    }
    state.enabled=true;
    const guardState=state;
    for(const method of guardedMethods){
      if(typeof wxObj[method]!=='function')continue;
      if(wxObj[method]===guardState.wrappers[method])continue;
      const original=wxObj[method];
      const wrapper=function(options={}){
        if(!guardState.enabled||guardState.wrappers[method]!==wrapper)return original.apply(this,arguments);
        guardState.blocked.push({method,url:options.url||'',timestamp:new Date().toISOString()});
        if(guardState.blocked.length>300)guardState.blocked.shift();
        const error={errMsg:method+':fail blocked by bridge redirect guard'};
        const hasCallbacks=['success','fail','complete'].some(name=>typeof options[name]==='function');
        if(!hasCallbacks)return Promise.reject(error);
        try{if(typeof options.fail==='function')options.fail.call(this,error);}
        finally{if(typeof options.complete==='function')options.complete.call(this,error);}
      };
      guardState.originals[method]=original;
      guardState.wrappers[method]=wrapper;
      wxObj[method]=wrapper;
    }
    globalThis[key]=state;
    return snapshot();
  })()`;
}

export function cloudHookExpression(action: "start" | "stop" | "read" | "clear", limit = 100): string {
  return `(() => {
    const action = ${JSON.stringify(action)};
    const key = '__WMPF_MCP_CLOUD_AUDIT__';
    let state = globalThis[key];
    if (action === 'read') return {ok:true, enabled:!!state?.enabled && state.cloud.callFunction===state.wrapper, calls:(state?.calls || []).slice(-${limit})};
    if (action === 'clear') { if (state) state.calls.length = 0; return {ok:true}; }
    if (action === 'stop') {
      if (state?.enabled) {
        if (state.cloud.callFunction === state.wrapper) state.cloud.callFunction = state.original;
        state.enabled = false;
      }
      return {ok:true,enabled:false};
    }
    const cloud = globalThis.wx?.cloud;
    if (!cloud || typeof cloud.callFunction !== 'function') return {ok:false,error:'wx.cloud.callFunction not found in appservice'};
    if (state?.enabled && cloud.callFunction === state.wrapper) return {ok:true,enabled:true,alreadyHooked:true};
    const clone = value => {
      let budget=20000;
      const seen=new WeakSet();
      const visit=(item,depth=0)=>{
        if(depth>8||budget<=0)return '[truncated]';
        if(item==null)return null;
        if(typeof item==='string'){const text=item.slice(0,Math.min(4000,budget));budget-=text.length;return text.length<item.length?text+'...[truncated]':text;}
        if(typeof item!=='object')return typeof item==='bigint'?String(item):typeof item==='function'?'[function]':item;
        if(seen.has(item))return '[circular]';
        seen.add(item);
        const out=Array.isArray(item)?[]:Object.create(null);
        for(const name of Object.keys(item).slice(0,100)){budget-=name.length;try{out[name]=visit(item[name],depth+1);}catch{out[name]='[unreadable]';}}
        return out;
      };
      try{return visit(value);}catch{return '[unreadable]';}
    };
    state = {cloud, original:cloud.callFunction, enabled:true, calls:state?.calls || []};
    state.wrapper = function(options = {}) {
      const record = {id:'cloud:' + Date.now() + ':' + Math.random().toString(16).slice(2),name:options.name || '',data:clone(options.data),timestamp:new Date().toISOString(),callStack:new Error().stack};
      state.calls.push(record);
      if (state.calls.length > 300) state.calls.splice(0,state.calls.length-300);
      const wrapped = {...options};
      // Adding callbacks to a Promise-style invocation can change the SDK's return type.
      if (typeof options.success === 'function' || typeof options.fail === 'function' || typeof options.complete === 'function') {
        wrapped.success = function(result) { record.result=clone(result); return options.success?.apply(this,arguments); };
        wrapped.fail = function(error) { record.error=clone(error); return options.fail?.apply(this,arguments); };
      }
      try {
        const task = state.original.call(this,wrapped);
        if (task && typeof task.then === 'function') task.then(result => {record.result=clone(result);}, error => {record.error=clone(error);});
        return task;
      } catch (error) { record.error=String(error); throw error; }
    };
    cloud.callFunction = state.wrapper;
    globalThis[key] = state;
    return {ok:true,enabled:true,alreadyHooked:false};
  })()`;
}

export function cloudCallExpression(name: string, data: Record<string, unknown>): string {
  return `(async () => {
    const cloud = globalThis.wx?.cloud;
    if (!cloud || typeof cloud.callFunction !== 'function') throw new Error('wx.cloud.callFunction not found');
    const result = await new Promise((resolve,reject) => {
      const timer = setTimeout(() => reject(new Error('Cloud call timed out after 12s; remote outcome is unknown. Do not retry automatically.')),12000);
      const done = value => {clearTimeout(timer);resolve(value);};
      const fail = error => {clearTimeout(timer);reject(new Error(error?.errMsg || error?.message || String(error)));};
      try {
        const task = cloud.callFunction({name:${JSON.stringify(name)},data:${JSON.stringify(data)},success:done,fail});
        if (task && typeof task.then === 'function') task.then(done,fail);
      } catch (error) {fail(error);}
    });
    return {ok:true,name:${JSON.stringify(name)},result};
  })()`;
}

export { cloudReferences } from "./cloud-analysis.js";
