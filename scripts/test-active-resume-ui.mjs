import assert from 'node:assert/strict';
import fs from 'node:fs';
import {createElement as h} from 'react';
import {act,create} from 'react-test-renderer';
import {moduleFor} from './test-support.mjs';

fs.mkdirSync('.tests',{recursive:true});
const entry='.tests/active-resume.tsx';
fs.writeFileSync(entry,`
export {SettingsNavigation} from '../frontend/components/SettingsNavigation';
export {BrowserResumeProvider,useResumeSelection} from '../frontend/features/settings/ResumeSelect';
`);
const {SettingsNavigation,BrowserResumeProvider,useResumeSelection}=await moduleFor(entry);
globalThis.IS_REACT_ACT_ENVIRONMENT=true;
const events=new Map(), oldFetch=globalThis.fetch;
globalThis.window={addEventListener:(key,fn)=>events.set(key,fn),removeEventListener:key=>events.delete(key)};
let saved='2',root;
globalThis.localStorage={getItem:()=>saved,setItem:(_,v)=>{saved=v;}};
const calls=[];
globalThis.fetch=async url=>{
  calls.push(url);
  return Response.json({primary:1,items:[{id:1,name:'A',emoji:'💻'},{id:2,name:'B',emoji:'🚀'}]});
};
function Picker(){return useResumeSelection(true,'filter').control;}
const marker=()=>root.root.findByProps({className:'active-resume-emoji'});
const choose=value=>act(async()=>root.root.findByType('select').props.onChange({target:{value}}));
try{
  await act(async()=>{
    root=create(h(BrowserResumeProvider,{user:'CI'},h(SettingsNavigation,{admin:false,active:false,tab:'general',onSelect:()=>true}),h(Picker)));
  });
  assert.equal(marker().children.join(''),'🚀');
  assert.match(marker().props['aria-label'],/B$/);
  await choose('1');
  assert.equal(marker().children.join(''),'💻');
  await choose('');
  assert.equal(marker().children.join(''),'💻');
  saved='2';
  await act(async()=>events.get('storage')({key:'itmap:resume:v1:CI'}));
  assert.equal(marker().children.join(''),'🚀');
  saved='3';
  await act(async()=>events.get('storage')({key:'itmap:resume:v1:CI'}));
  assert.equal(marker().children.join(''),'💻');
  assert.deepEqual(calls,['/api/profile/resumes?view=options']);
  console.log('PASS: активное резюме в меню, выбор, все резюме, синхронизация вкладок, отсутствующий слот');
}finally{
  if(root)await act(async()=>root.unmount());
  globalThis.fetch=oldFetch;
  delete globalThis.window;
  delete globalThis.localStorage;
}
