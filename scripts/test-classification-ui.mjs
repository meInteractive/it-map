import assert from 'node:assert/strict';
import fs from 'node:fs';
import {createElement as h} from 'react';
import {create,act} from 'react-test-renderer';
import {moduleFor} from './test-support.mjs';
fs.mkdirSync('.tests',{recursive:true});
fs.writeFileSync('.tests/classification-ui.tsx',"export * from '../frontend/features/settings/Classification';export {clearCache} from '../frontend/api/client';");
const ui=await moduleFor('.tests/classification-ui.tsx');
const previous={fetch:globalThis.fetch,window:globalThis.window};
globalThis.window={addEventListener(){},removeEventListener(){}};globalThis.IS_REACT_ACT_ENVIRONMENT=true;
let root,calls=[],hold=false,release;
let settings={maxLength:5000,roles:[{roleId:1,name:'IT Manager',enabled:true,markdown:'saved',revision:1,updatedAt:'2026-10-13',defaultMarkdown:'standard',descendants:[{id:2,path:'IT Manager → Руководитель разработки'}]},{roleId:3,name:'Журналист',enabled:true,markdown:'journalist',revision:1,updatedAt:'2026-10-13',defaultMarkdown:'journalist default',descendants:[]}]};
const result={title:'Senior Product Manager',status:'incomplete',model:'typesafe/jev-1.13',accepted:true,durationMs:250,requestDurationMs:200,costRub:null,rubPerUsd:85,results:[{roleId:1,name:'IT Manager',promptRevision:1,decision:'match',error:null},{roleId:3,name:'Журналист',promptRevision:1,decision:null,error:{code:'network',message:'Провайдер недоступен'}}]};
globalThis.fetch=async(url,options={})=>{
 if(options.method){const body=JSON.parse(options.body);calls.push({url,body});if(hold)await new Promise(resolve=>{release=resolve;});
  if(url==='/api/classification/test')return Response.json(result);
  const id=Number(url.split('/').at(-1));settings={...settings,roles:settings.roles.map(r=>r.roleId!==id?r:{...r,...body,revision:r.revision+1})};return Response.json(settings.roles.find(r=>r.roleId===id));
 }
 if(url.startsWith('/api/scheduler/sources'))return Response.json({sources:[],total:0,page:1,pageSize:30});
 if(url.startsWith('/api/scheduler/queue'))return Response.json({jobs:[],total:0,page:1,pageSize:30});
 if(url==='/api/scheduler')return Response.json({
  settings:{enabled:true,ownerName:'CI',dayBudgetUsd:10,monthBudgetUsd:100,revision:1,
   favoritesOnly:true,agenciesEnabled:false,sourceIds:[],intervalDays:7,vacancyAgeDays:3,priorities:{}},
  sourceOptions:[],counts:{},runs:[],attempts:[],statistics:{sources:0,found:0,accepted:0,imported:0},
  spending:{dayUsd:0,monthUsd:0,byType:[]},
 });
 if(url==='/api/vacancy-details')return Response.json({statistics:{accepted:0,pendingFetch:0,textLoaded:0,pendingLLM:0,extracted:0,ready:0,fetchErrors:0,llmErrors:0},jobs:[],candidates:[]});
 if(url==='/api/apify/settings')return Response.json({enabled:false,paidAllowed:false,revision:0,profiles:Object.fromEntries(['free','starter'].map(p=>[p,{configured:false,keyMask:'',account:null,lastError:'',limits:{priceUsd:p==='free'?0:19,creditsUsd:p==='free'?5:19}}]))});
 if(url==='/api/apify/usage')return Response.json({profiles:{free:null,starter:null},active:[]});
 if(url.startsWith('/api/firecrawl/usage'))return Response.json({mode:'free',fresh:false,status:'unknown',reason:'Обновите статистику',checkedAt:null,limits:{credits:1000,scrapePerMinute:10,browsers:2,appConcurrency:1},budget:null});
 if(url==='/api/firecrawl/settings')return Response.json({configured:false,keyMask:'',enabled:false,maxPages:3,concurrency:1,timeoutMs:45000,proxy:'basic',enhancedAllowed:false,revision:0,connectionStatus:'missing',lastError:'',checkedAt:null});
 if(url==='/api/firecrawl/sources')return Response.json({sources:[]});
 if(url==='/api/hh/role-settings')return Response.json({roles:[]});
 if(url==='/api/hh/professional-roles')return Response.json({categories:[]});
 return Response.json(settings);
};
const submit=node=>node.props.onSubmit({preventDefault(){}});
const text=()=>JSON.stringify(root.toJSON());
try{
 settings.maxLength=10000;
 await act(async()=>{root=create(h(ui.ClassificationPrompts));});
 assert.match(text(),/10\s?000|10000/);
 assert.equal(root.root.findAllByType('textarea').length,2,'one prompt per root');
 const standard=root.root.findAllByType('button').find(b=>b.children.join('')==='Восстановить стандартный промт');
 await act(async()=>standard.props.onClick());assert.equal(root.root.findAllByType('textarea')[0].props.value,'standard');assert.equal(calls.length,0,'restore awaits explicit save');
 await act(async()=>submit(root.root.findAllByType('form')[0]));assert.deepEqual(calls[0],{url:'/api/classification/prompts/1',body:{markdown:'standard',revision:1}});
 await act(async()=>root.unmount());
 await act(async()=>{root=create(h(ui.ParsingSettings));});
 await act(async()=>root.root.findByProps({id:'parser-tab-scope'}).props.onClick());
 assert.equal(root.root.findAllByType('input').filter(n=>String(n.props['aria-label']||'').startsWith('Парсинг включён:')).length,2,'no descendant toggle');
 assert.match(text(),/IT Manager → Руководитель разработки/);
 const toggle=root.root.findByProps({'aria-label':'Парсинг включён: IT Manager'}),toggleForm=root.root.findAllByType('form').find(f=>f.findAllByType('input').some(i=>i.props['aria-label']==='Парсинг включён: IT Manager'));
 await act(async()=>toggle.props.onChange({currentTarget:{form:{requestSubmit(){return submit(toggleForm);}}}}));
 assert.deepEqual(calls.at(-1),{url:'/api/classification/roles/1',body:{enabled:false,revision:2}});
 await act(async()=>root.unmount());
 ui.clearCache();
 await act(async()=>{root=create(h(ui.ParsingSettings));});
 await act(async()=>root.root.findByProps({id:'parser-tab-scope'}).props.onClick());
 assert.equal(root.root.findByProps({'aria-label':'Парсинг включён: IT Manager'}).props.checked,false);
 await act(async()=>root.unmount());
 await act(async()=>{root=create(h(ui.ClassificationPrompts));});
 assert.equal(root.root.findAllByType('textarea')[0].props.value,'standard');
 await act(async()=>root.unmount());
 await act(async()=>{root=create(h(ui.ParsingSettings));});
 await act(async()=>root.root.findByProps({id:'parser-tab-diagnostics'}).props.onClick());
 const toolSelect=root.root.findAllByType('select').find(s=>s.findAllByType('option').some(o=>o.props.value==='title'));await act(async()=>toolSelect.props.onChange({target:{value:'title'}}));
 const title=root.root.findByProps({'aria-label':'Название вакансии для классификации'});
 await act(async()=>title.props.onChange({target:{value:'Senior Product Manager'}}));
 const testForm=root.root.findAllByType('form').find(f=>f.findAllByProps({'aria-label':'Название вакансии для классификации'}).length);hold=true;
 await act(async()=>{void submit(testForm);void submit(testForm);});assert.equal(calls.filter(c=>c.url==='/api/classification/test').length,1,'same-render double submit guarded');
 assert.equal(testForm.findByType('fieldset').props.disabled,true);
 await act(async()=>release());hold=false;assert.match(text(),/Подходит/);assert.match(text(),/Техническая ошибка/);assert.ok(!text().includes('Не подходит'),'technical error is not reject');assert.match(text(),/достоверную сумму/);
 await act(async()=>root.unmount());
 await act(async()=>{root=create(h(ui.ClassificationTest,{enabled:false}));});assert.equal(root.root.findByType('fieldset').props.disabled,true,'no request without active prompts');
 await act(async()=>root.unmount());
 await act(async()=>{root=create(h(ui.ClassificationResultView,{result:{...result,status:'incomplete',accepted:null}}));});assert.match(text(),/Классификация не завершена/);
 console.log('Classification UI: dynamic prompt editors/default save, root-only switches, saved revisions, busy/double-submit, partial errors/unknown cost and no-active states passed');
}finally{if(root)await act(async()=>root.unmount());ui.clearCache();Object.assign(globalThis,previous);}
