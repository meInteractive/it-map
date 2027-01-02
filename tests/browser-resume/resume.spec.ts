import {test,expect} from '@playwright/test';

const jobID='12345678-1234-4234-8234-123456789abd';
for(const status of ['pending','failed','cancelled']){
test('Управление очередью '+status,async({page})=>{
 const writes:string[]=[];
 let current=status;
 await page.route(url=>url.pathname.startsWith('/api/'),async route=>{
  const req=route.request(),path=new URL(req.url()).pathname;
  if(path==='/api/session')return route.fulfill({json:{isAdmin:true,name:'CI_OWNER'}});
  if(req.method()==='POST'){
   writes.push(path);
   current=status==='pending'?'cancelled':'pending';
   return route.fulfill({json:{ok:true}});
  }
  if(path==='/api/scheduler/queue')return route.fulfill({json:{jobs:[{id:jobID,type:'scan_source',company_id:1,candidate_id:null,source_id:'hh',priority:20,status:current,run_after:0,attempts:0,max_attempts:4,last_error:'',companyName:'CI test'}],total:1,page:1,pageSize:20}});
  if(path==='/api/scheduler')return route.fulfill({json:{sourceOptions:[],settings:{enabled:true,ownerName:'CI_OWNER',dayBudgetUsd:1,monthBudgetUsd:1,revision:1,cloudConnected:false,favoritesOnly:false,sourceIds:['hh'],intervalDays:7,priorities:{}},counts:{pending:1,running:0},runs:[],attempts:[],statistics:{sources:0,found:0,accepted:0,imported:0},spending:{dayUsd:0,monthUsd:0,byType:[],timezone:'Europe/Moscow'},lastSignalAt:null,nextSignalAt:null,cloudStatus:''}});
  return route.fulfill({status:503,json:{error:'CI unavailable'}});
 });
 await page.goto('/');
 await page.getByRole('tab',{name:'Диагностика'}).click();
 const row=page.getByRole('row').filter({hasText:'CI test'});
 await expect(row).toBeVisible();
 await expect(row.getByText('Продолжить HH')).toHaveCount(0);
 const menu=row.getByLabel('Действия с заданием');
 if(status==='cancelled'){await expect(menu).toHaveCount(0);return;}
 const cancel=status==='pending';
 const button=row.getByRole('button',{name:cancel?'Отменить задание':'Повторить'});
 await expect(button).toBeHidden();
 await menu.click();
 page.once('dialog',d=>d.dismiss());
 await button.click();
 expect(writes).toEqual([]);
 page.once('dialog',d=>d.accept());
 await button.click();
 await expect(row.getByText(cancel?'Отменено':'Ожидает обработки')).toBeVisible();
 expect(writes).toEqual(['/api/scheduler/jobs/'+jobID+'/'+(cancel?'checked-cancel':'checked-retry')]);
});
}

test('возраст вакансий по умолчанию три дня и сохраняется режим всех вакансий',async({page})=>{
 const saved:Record<string,unknown>[]=[];
 const settings={enabled:false,ownerName:'CI_OWNER',dayBudgetUsd:0,monthBudgetUsd:0,revision:1,cloudConnected:false,favoritesOnly:false,sourceIds:['hh'],intervalDays:7,priorities:{}};
 await page.route(url=>url.pathname.startsWith('/api/'),async route=>{
  const req=route.request(),path=new URL(req.url()).pathname;
  if(path==='/api/scheduler/settings'&&req.method()==='PUT'){
   const body=req.postDataJSON();saved.push(body);
   return route.fulfill({json:{...settings,...body,revision:2}});
  }
  if(path==='/api/scheduler')return route.fulfill({json:{sourceOptions:[{id:'hh',name:'HH',supported:true,reason:null}],settings,counts:{pending:0,running:0},runs:[],attempts:[],statistics:{sources:0,found:0,accepted:0,imported:0},spending:{dayUsd:0,monthUsd:0,byType:[],timezone:'Europe/Moscow'},lastSignalAt:null,nextSignalAt:null,cloudStatus:''}});
  return route.fulfill({status:503,json:{error:'CI unavailable'}});
 });
 await page.goto('/');
 await page.getByRole('tab',{name:'Источники и правила'}).click();
 const age=page.getByLabel('Возраст вакансий');
 await expect(age).toHaveValue('3');
 await age.selectOption('0');
 await page.getByRole('button',{name:'Сохранить область и источники'}).click();
 await expect.poll(()=>saved.length).toBe(1);
 expect(saved[0].vacancyAgeDays).toBe(0);
 await expect(page.getByRole('status').filter({hasText:'Общие настройки парсинга сохранены.'})).toBeVisible();
});

test('роли HH выбираются независимо для каждого направления',async({page})=>{
 const saved:Record<string,unknown>[]=[];
 const generation='12345678-1234-4234-8234-123456789abd';
 await page.route(url=>url.pathname.startsWith('/api/'),async route=>{
  const req=route.request(),path=new URL(req.url()).pathname;
  if(path==='/api/hh/role-settings'&&req.method()==='PUT'){const body=req.postDataJSON();saved.push(body);return route.fulfill({json:{...body,name:body.roleId===1?'IT Manager':'Журналист',revision:body.revision+1}});}
  if(path==='/api/hh/role-settings')return route.fulfill({json:{generation,roles:[{roleId:1,name:'IT Manager',revision:0,roleIds:[]},{roleId:2,name:'Журналист',revision:0,roleIds:[]}]}});
  if(path==='/api/hh/professional-roles')return route.fulfill({json:{categories:[{id:'1',name:'ИТ',roles:[{id:'36',name:'CIO'},{id:'107',name:'Руководитель проектов'}]},{id:'2',name:'Другое',roles:[{id:'107',name:'Руководитель проектов'}]}]}});
  if(path==='/api/scheduler')return route.fulfill({json:{sourceOptions:[],settings:{enabled:false,ownerName:'CI_OWNER',dayBudgetUsd:0,monthBudgetUsd:0,revision:1,cloudConnected:false,favoritesOnly:false,sourceIds:['hh'],intervalDays:7,priorities:{}},counts:{pending:0,running:0},runs:[],attempts:[],statistics:{sources:0,found:0,accepted:0,imported:0},spending:{dayUsd:0,monthUsd:0,byType:[],timezone:'Europe/Moscow'},lastSignalAt:null,nextSignalAt:null,cloudStatus:''}});
  return route.fulfill({status:503,json:{error:'CI unavailable'}});
 });
 await page.goto('/');await page.getByRole('tab',{name:'Источники и правила'}).click();
 const it=page.locator('article').filter({has:page.getByRole('heading',{name:'IT Manager'})});
 const news=page.locator('article').filter({has:page.getByRole('heading',{name:'Журналист'})});
 await it.getByText('ИТ',{exact:true}).click();await it.getByLabel('Руководитель проектов').first().check();
 await it.getByText('Другое',{exact:true}).click();await expect(it.getByLabel('Руководитель проектов').last()).toBeChecked();
 await news.getByText('ИТ',{exact:true}).click();await expect(news.getByLabel('Руководитель проектов').first()).not.toBeChecked();
 await it.getByRole('button',{name:'Сохранить роли HH'}).click();await expect.poll(()=>saved.length).toBe(1);
 expect(saved[0]).toMatchObject({generation,roleId:1,revision:0,roleIds:['107']});
 await news.getByLabel('CIO').check();await news.getByRole('button',{name:'Сохранить роли HH'}).click();await expect.poll(()=>saved.length).toBe(2);
 expect(saved[1]).toMatchObject({generation,roleId:2,revision:0,roleIds:['36']});
});
