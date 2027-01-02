import assert from 'node:assert/strict';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { chromium } from 'playwright';
import { build } from 'esbuild';

const extension = resolve(process.argv[2] ?? 'dist/hh-applicant');
const profile = await mkdtemp(join(tmpdir(), 'itmap-hh-browser-'));
const dev = 'https://m-dev.startmobile.us';
const confirmation = 'Настоящим подтверждаю достоверность сведений.';
const choiceQuestion = confirmation + '\nВарианты ответа (верни точный текст одного варианта): ["Да","Нет"]';
const salaryQuestion = 'От какой суммы рассматриваешь предложения? (укажи в net - на руки)';
const commandID = 'a'.repeat(32);
const letter = 'Первый абзац\n\nВторой абзац';
const vacancyURL = (id) => 'https://hh.ru/vacancy/' + id;
const launchOptions = {
  channel: 'chromium',
  executablePath: process.env.ITMAP_BROWSER_EXECUTABLE,
  ignoreDefaultArgs: ['--disable-extensions'],
  args: ['--disable-extensions-except=' + extension, '--load-extension=' + extension],
};
let context;
try {
  context = await chromium.launchPersistentContext(profile, launchOptions);
  const isExtensionWorker = (worker) =>
    /^chrome-extension:\/\/[^/]+\/background\.js$/.test(worker.url());
  const extensionWorker =
    context.serviceWorkers().find(isExtensionWorker) ??
    (await context.waitForEvent('serviceworker', {
      predicate: isExtensionWorker,
      timeout: 30000,
    }));

  const claims = [];
  const observed = [];
  const traces = [];
  let draftRequests = 0;
  let confirmAccuracy = true;
  await context.route('**/*', (route) => new URL(route.request().url()).protocol === "chrome-extension:" ? route.continue() : route.abort());
  await context.route(dev + '/**', async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === '/api/hh-application-commands/' + commandID + '/trace') {
      traces.push([url.searchParams.get('stage'), url.searchParams.get('version')]);
      await route.fulfill({ status: 204 });
      return;
    }
    if (url.pathname === '/api/hh-application-commands/' + commandID + '/claim') {
      assert.equal(route.request().method(), 'POST');
      const id = url.searchParams.get('hhVacancyId');
      claims.push(id);
      await route.fulfill({ status: ['101', '303', '404', '507', '508', '509', '510', '511', '512', '513', '514'].includes(id) ? 204 : 409 });
      return;
    }
    if (url.pathname === '/api/hh-application-commands/' + commandID + '/browser-result') {
      assert.equal(route.request().method(), 'POST');
      observed.push([url.searchParams.get('hhVacancyId'), url.searchParams.get('result')]);
      await route.fulfill({ status: 204 });
      return;
    }
    if (url.pathname === '/api/session') return route.fulfill({ json: { name: 'CI' } });
    if (url.pathname === '/api/hh/question-drafts') {
      draftRequests++;
      const {resumeUser, resumeId, vacancyId, ...payload} = route.request().postDataJSON();
      assert.equal(resumeUser,'CI');
      assert.equal(resumeId,2);
      assert.match(vacancyId,/^[0-9]+$/);
      if (payload.questions?.[0] === choiceQuestion) {
        assert.deepEqual(payload, { questions: [choiceQuestion] });
        await route.fulfill({ json: { model: "ci-model", answers: [{ index: 0, answer: confirmAccuracy ? 'Да' : '', needsReview: !confirmAccuracy }] } });
        return;
      }
      assert.deepEqual(payload, { questions: [salaryQuestion] });
      await route.fulfill({ json: { model: "ci-model", answers: [{ index: 0, answer: '250 000 рублей на руки', needsReview: false }] } });
      return;
    }
    await route.fulfill({ contentType: 'text/html; charset=utf-8', body: '<script>localStorage.setItem("itmap:resume:v1:CI","2")</script><main>IT Map fixture</main>' });
  });
  await context.route('https://hh.ru/vacancy/**', async (route) => {
    const automaticLetter = /\/(303|404)$/.test(route.request().url());
    const showDelivery = route.request().url().endsWith('/303');
    await route.fulfill({ contentType: 'text/html; charset=utf-8', body: `
      <main>
        ${/\/(998|101)$/.test(route.request().url()) ? '' : '<a data-qa="mainmenu_profile-link" href="/applicant/resumes">Профиль</a>'}
        ${route.request().url().endsWith('/998') ? '<input autocomplete="current-password">' : ''}
        <button data-qa="vacancy-response-link-top" id="apply" ${route.request().url().endsWith('/303') ? 'hidden' : ''}>Откликнуться</button>
        <output id="clicks">0</output>
        <section id="delivery" hidden>
          ${showDelivery ? '<div>Резюме доставлено<div>Связаться с работодателем можно в чате</div></div>' : '<h2>Резюме доставлено</h2>'}
          <div>
            <button type="button" id="attach"><span>Приложить сопроводительное</span></button>
            <button type="button" data-qa="vacancy-response-link-view-topic" id="chat">Чат</button>
          </div>
        </section>
        ${showDelivery ? '<button type="button" id="other-attach">Приложить сопроводительное</button>' : ''}
        <dialog>
          <button type="button" id="expand">Добавить сопроводительное письмо</button>
          <button type="button" id="submit">Отправить</button>
          <output id="sent">0</output>
        </dialog>
      </main>
      <script>
        const dialog = document.querySelector('dialog');
        if (${automaticLetter}) {
          dialog.innerHTML = '<h2>Сопроводительное письмо</h2><textarea></textarea><button type="submit" id="submit">Отправить</button><output id="sent">0</output>';
          document.querySelector('#attach').onclick = () => dialog.showModal();
          document.querySelector('#chat').onclick = () => { window.unexpectedClick = true; };
          document.querySelector('#other-attach')?.addEventListener('click', () => { window.unexpectedClick = true; });
        }
        if (location.pathname.endsWith('/303')) {
          setTimeout(() => { document.querySelector('#apply').hidden = false; }, 1200);
        }
        document.querySelector('#apply').onclick = () => {
          document.querySelector('#clicks').textContent = Number(document.querySelector('#clicks').textContent) + 1;
          if (${automaticLetter}) {
            if (${showDelivery}) document.querySelector('#delivery').hidden = false;
          } else if (location.pathname.endsWith('/101')) {
            setTimeout(() => { document.querySelector('#delivery').hidden = false; }, 100);
          } else dialog.showModal();
        };
        if (!${automaticLetter}) document.querySelector('#expand').onclick = () => {
          const field = document.createElement('textarea');
          field.setAttribute('data-qa', 'vacancy-response-popup-form-letter-input');
          document.querySelector('#expand').replaceWith(field);
        };
        document.querySelector('#submit').onclick = () => {
          const sent = document.querySelector('#sent');
          sent.textContent = Number(sent.textContent) + 1;
        };
      </script>` });
  });
  await context.route(/https:\/\/hh\.ru\/vacancy\/50[789]$/, async (route) => {
    const id = new URL(route.request().url()).pathname.split('/').pop();
    await route.fulfill({ contentType: 'text/html; charset=utf-8', body: `
      <main><button data-qa="vacancy-response-link-top" id="apply">Откликнуться</button></main>
      <dialog>
        <div>Отклик на вакансию</div>
        ${id === '508' ? '<div data-qa="vacancy-response-question vacancy-response-question_one"><input type="radio"></div>' : ''}
        <textarea placeholder="Сопроводительное письмо">${id === '509' ? 'Мой текст' : ''}</textarea>
        <button type="button" id="generate">Сгенерировать</button>
        <button type="button" id="submit" ${id === '509' ? '' : 'disabled'}>Откликнуться</button>
      </dialog>
      <output id="sent">0</output>
      <script>
        const dialog = document.querySelector('dialog');
        document.querySelector('#apply').onclick = () => dialog.showModal();
        const submit = document.querySelector('#submit');
        dialog.querySelector('textarea').oninput = () => setTimeout(() => { submit.disabled = false; }, 150);
        submit.onclick = () => {
          const output = document.querySelector('#sent');
          output.textContent = Number(output.textContent) + 1;
        };
        document.querySelector('#generate').onclick = () => { window.generated = true; };
      </script>` });
  });
  await context.route(vacancyURL('510'), (route) => route.fulfill({
    contentType: 'text/html; charset=utf-8',
    body: `<main>
      <p>Вам недоступна эта вакансия. Войдите как пользователь с доступом.</p>
      <input autocomplete="current-password">
      <button data-qa="vacancy-response-link-top" onclick="window.clicked = true">Откликнуться</button>
    </main>`,
  }));
  const autoResponseURL = 'https://hh.ru/applicant/vacancy_response?vacancyId=511';
  await context.route(vacancyURL('511'), (route) => route.fulfill({
    contentType: 'text/html; charset=utf-8',
    body: `<button data-qa="vacancy-response-link-top" onclick="location.href='${autoResponseURL}'">Откликнуться</button>`,
  }));
  await context.route(autoResponseURL, (route) => route.fulfill({
    contentType: 'text/html; charset=utf-8',
    body: `<form>
      <h2>Ответьте на вопросы</h2>
      <div><div><div><p>${confirmation}</p></div></div><div></div><div>
        <label><div><span><input type="checkbox" name="field-7"></span><div><span>Да</span></div></div></label>
        <label><div><span><input type="checkbox" name="field-7"></span><div><span>Нет</span></div></div></label>
      </div></div>
      <button type="button" onclick="window.submitted = true">Откликнуться</button>
    </form>`,
  }));
  const [page] = context.pages();
  await page.goto(dev);
  // GO-494. Временная вкладка, две страницы, повтор и чтение только недостающей карточки.
  const imports = [], backfilled = [];
  await context.route(dev+'/api/applications/import-hh', async route=>{
    const row=route.request().postDataJSON();
    if(row.dateOnly){
      backfilled.push(row);
      return route.fulfill({json:{result:'dated'}});
    }
    imports.push(row);
    if(row.vacancy==='811'||row.vacancy==='813') return route.fulfill({json:{result:'updated',needDate:true}});
    await route.fulfill({json:{result:row.vacancy==='812'?(row.description?'company':'detail'):'updated'}});
  });
  let unknownLayout=false;
  let historyMode='';
  const visited=[];

  await context.route('https://hh.ru/applicant/negotiations*',route=>{
    if(historyMode){
      const n=Number(new URL(route.request().url()).searchParams.get('page'));
      visited.push(n);
      if(historyMode==='long')return route.fulfill({contentType:'text/html; charset=utf-8',body:'<article><a href="/vacancy/'+(2000+n)+'">Demo</a><span>Ожидание: <span>Просмотрен</span></span></article>'+(n<5?'<a href="?page='+(n+1)+'">Далее</a>':'')});
      const labels=['Отказ: не подошли','Ожидание: резюме не просмотрено','Собеседование','Приглашение','Выход на работу'];
      const rows=Array.from({length:n===0?20:16},(_,i)=>{
        const label=historyMode==='skip' && n===0?'Неизвестно':labels[i%labels.length];
        const badge='<span><span><span>'+label+'</span></span></span>';
        if(i%2===0)return '<div data-qa="negotiations-item"><header><i>'+label+'</i></header><section><li><a href="/vacancy/'+(900+n*20+i)+'">Demo</a><span data-qa="negotiation-employer">CI</span></li></section></div>';
        return '<div data-qa="negotiations-item"><div>'+(i%2?'<button>'+badge+'</button>':badge)+'</div><div><section><div><a href="/vacancy/'+(900+n*20+i)+'">Demo</a><span data-qa="negotiation-employer">CI</span></div></section></div><button data-qa="chat">Сообщение</button></div>';
      }).join('');
      return route.fulfill({contentType:'text/html; charset=utf-8',body:'<main><button><span>Отказ</span> 10</button>'+rows+'</main>'});
    }
    if(unknownLayout)return route.fulfill({contentType:'text/html; charset=utf-8',body:'<main><div><a href="/vacancy/814">Demo</a><span data-qa="message">Отказ</span></div><div><a href="/vacancy/815">Demo</a></div><span>Просмотрен</span></main>'});
    const second=route.request().url().includes('?page=1');
    const item=(id,status)=>`<div data-qa="negotiations-item"><a href="/vacancy/${id}?tracking=1">Demo</a><span data-qa="negotiations-item-status">${status}</span></div>`;
    return route.fulfill({contentType:'text/html; charset=utf-8',body:second?item(811,'Отказ')+item(812,'Приглашение'): `<main><aside><a href="/vacancy/999">Другая</a><span>Отказ</span></aside><div id="rows"></div><a data-qa="pager-next" href="?page=1">Далее</a><script>setTimeout(()=>document.querySelector('#rows').innerHTML='<div><div><a href="/vacancy/811">Demo</a></div><div><span>Отказ</span></div></div><div data-vacancy-id="813"><span>Не просмотрен</span></div>',900)</script></main>`});
  });
  await context.route(vacancyURL('811'),route=>route.fulfill({contentType:'text/html; charset=utf-8',body:'<a href="/employer/52">Рекомендация</a><h1>CI</h1><div class="vacancy-creation-time">Вакансия опубликована 7 декабря 2025 в Москве</div><a href="/employer/42"><span data-qa="vacancy-company-name">Работодатель</span></a><div data-qa="vacancy-description"><p>Текст</p></div>'}));
  await context.route(vacancyURL('813'),route=>route.fulfill({status:404,body:'Archived'}));
  await context.route(vacancyURL('812'),route=>route.fulfill({contentType:'text/html; charset=utf-8',body:'<a href="/employer/52">Рекомендация</a><h1>CI</h1><div class="vacancy-creation-time">Вакансия опубликована 7 декабря 2025 в Москве</div><a href="/employer/42"><span data-qa="vacancy-company-name">Работодатель</span></a><div data-qa="vacancy-description"><p>Текст</p></div>'}));
  const ui=await build({stdin:{contents:`import {createRoot} from 'react-dom/client';
    import {HHImport} from './frontend/features/applications/HHImport';
    createRoot(document.querySelector('main')).render(<HHImport user="CI" resumeId={2} locked={false}/>);`,resolveDir:process.cwd(),loader:'tsx'},write:false,jsx:'automatic',bundle:true});
  await page.addScriptTag({content:ui.outputFiles[0].text});
  await page.getByText('Импорт из HH').click();
  await page.getByText(/Новых компаний с вакансиями и откликами 1/).waitFor({timeout:15000});
  assert.deepEqual(imports.map(r=>[r.vacancy,r.resumeId]),[['811',2],['813',2],['812',2],['812',2]]);
  assert.deepEqual(imports.map(r=>r.status),['отказ','не просмотрен','приглашение','приглашение']);
  assert.match(await page.getByRole('status').innerText(),/Отказов распознано 1 .*Подтверждено в IT Map 1 из 1/);
  await page.waitForTimeout(300);
  await page.reload();
  await page.addScriptTag({content:ui.outputFiles[0].text});
  await page.getByText(/Последний импорт .*Подтверждено в IT Map 1 из 1/).waitFor({timeout:5000});
  assert.deepEqual(backfilled,[{vacancy:'811',resumeId:2,status:'отказ',dateOnly:true,publishedAt:'2025-12-07'}]);
  await page.getByText(/Дат публикации добавлено 1/).waitFor({timeout:5000});
  await page.getByText(/Не удалось получить дату публикации 1/).waitFor({timeout:5000});
  assert.equal(imports[3].publishedAt,'2025-12-07');
  assert.equal(imports[3].employer,'42');
  assert.equal(imports[3].name,'Работодатель');
  assert.equal(imports[3].description,'Текст');
  await page.waitForTimeout(300);
  historyMode='all';
  await page.getByText('Импорт из HH').click();
  await page.getByText(/Страниц прочитано 2 .*Найдено вакансий 36 .*Импортировано 36/).waitFor({timeout:20000});
  assert.deepEqual(visited,[0,1]);
  assert.deepEqual(imports.slice(4,9).map(r=>r.status),['отказ','на рассмотрении','собеседование','приглашение','оффер']);
  await page.waitForTimeout(300);
  historyMode='skip';
  await page.getByText('Импорт из HH').click();
  await page.getByText(/Страниц прочитано 2 .*Импортировано 16 .*Не прочитано 20/).waitFor({timeout:25000});
  await page.waitForTimeout(300);
  await page.getByLabel('Начать со страницы HH').fill('2');
  await page.getByText('Импорт из HH').click();
  await page.getByText(/Страниц прочитано 1 .*Импортировано 16/).waitFor({timeout:15000});
  assert.deepEqual(visited,[0,1,0,1,1]);
  await page.getByLabel('Начать со страницы HH').fill('1');
  await page.waitForTimeout(300);
  historyMode='long';
  await page.getByText('Импорт из HH').click();
  await page.getByText(/Страниц прочитано 5 .*Импортировано 5/).waitFor({timeout:15000});
  await page.waitForTimeout(300);
  await page.getByText('Продолжить со страницы 6').click();
  await page.getByText(/Страниц прочитано 1 .*Импортировано 1/).waitFor({timeout:15000});
  assert.deepEqual(visited.slice(-6),[0,1,2,3,4,5]);
  assert.equal(imports.at(-1).vacancy,'2005');
  await page.getByLabel('Начать со страницы HH').fill('1');
  await page.waitForTimeout(300);
  historyMode='';
  unknownLayout=true;
  await page.getByText('Импорт из HH').click();
  await page.getByText(/не распознаны статусы откликов.*2/).waitFor({timeout:20000});
  assert.equal(imports.length,78);
  await page.waitForTimeout(300);
  await page.reload();
  console.log('GO-494: импорт откликов через расширение прошёл');

  async function request(type, input) {
    return page.evaluate(({ type, input }) => new Promise((resolve, reject) => {
      const nonce = crypto.randomUUID();
      function receive(event) {
        if (event.source !== window || event.origin !== location.origin || event.data?.nonce !== nonce ||
            !['itmap:hh-extension:pong', 'itmap:hh-extension:vacancy-opened'].includes(event.data.type)) return;
        clearTimeout(timeout);
        window.removeEventListener('message', receive);
        resolve(event.data);
      }
      const timeout = setTimeout(() => reject(new Error('Extension timed out: ' + type)), 10000);
      window.addEventListener('message', receive);
      window.postMessage({ type, nonce, ...input }, location.origin);
    }), { type, input });
  }

  assert.equal((await request('itmap:hh-extension:ping')).protocol, 1);
  const unavailableNotice = page.evaluate(() => new Promise((resolve) => {
    window.addEventListener('message', function observe(event) {
      if (event.data?.type !== 'itmap:hh-extension:trace' || event.data.stage !== 'vacancy_unavailable') return;
      window.removeEventListener('message', observe);
      resolve(event.data.commandID);
    });
  }));
  const unavailableTab = context.waitForEvent('page');
  const unavailableResult = page.waitForResponse((response) =>
    response.url().includes('/browser-result?hhVacancyId=510&result=vacancy_unavailable'));
  assert.equal((await request('itmap:hh-extension:start-with-letter', { vacancyID: '510', commandID, letter })).opened, true);
  const unavailablePage = await unavailableTab;
  await unavailablePage.waitForURL(vacancyURL('510'));
  assert.equal((await unavailableResult).status(), 204);
  assert.equal(await unavailableNotice, commandID);
  assert.equal(claims.includes('510'), false);
  assert.equal(await unavailablePage.evaluate(() => Boolean(window.clicked)), false);


  const connectionBundle = await build({
    entryPoints: ['frontend/lib/hh-extension.ts'],
    bundle: true,
    write: false,
    format: 'iife',
    globalName: 'hhConnection',
  });
  await page.addScriptTag({ content: connectionBundle.outputFiles[0].text });
  const recovered = await page.evaluate(async () => {
    let replies = 0;
    function dropFirstReply(event) {
      if (event.data?.type === 'itmap:hh-extension:pong' && ++replies === 1) {
        event.stopImmediatePropagation();
      }
    }
    window.addEventListener('message', dropFirstReply, true);
    try {
      const result = await hhConnection.checkHHExtensionConnection();
      return { result, replies };
    } finally {
      window.removeEventListener('message', dropFirstReply, true);
    }
  });
  assert.deepEqual(recovered, { result: 'connected', replies: 2 });

  for (const vacancyID of ['999', '998']) {
    const opened = context.waitForEvent('page');
    const denied = vacancyID === '999'
      ? context.waitForEvent('response', { predicate: (r) => r.url().endsWith('hhVacancyId=999') })
      : context.waitForEvent('response', { predicate: (r) => new URL(r.url()).searchParams.get('stage') === 'login_required' });
    assert.equal((await request('itmap:hh-extension:start-application', { vacancyID, commandID })).opened, true);
    const tab = await opened;
    await tab.waitForURL(vacancyURL(vacancyID), { waitUntil: 'domcontentloaded' });
    assert.equal((await denied).status(), vacancyID === '999' ? 409 : 204);
    assert.equal(await tab.locator('#clicks').textContent(), '0');
    await tab.close();
  }

  const clickReceipt = context.waitForEvent('response', {
    predicate: (response) => response.url().includes('/browser-result?'),
  });
  const basicDelivery = context.waitForEvent('response', {
    predicate: (response) => new URL(response.url()).searchParams.get('stage') === 'resume_delivered',
  });
  const basicPage = context.waitForEvent('page');
  assert.equal((await request('itmap:hh-extension:start-application', { vacancyID: '101', commandID })).opened, true);
  const basic = await basicPage;
  await basic.waitForURL(vacancyURL('101'), { waitUntil: 'domcontentloaded' });
  await basic.waitForFunction(() => document.querySelector('#clicks')?.textContent === '1');
  assert.equal(await basic.locator('#sent').textContent(), '0');
  assert.deepEqual(claims, ['999', '101']);
  assert.equal((await clickReceipt).status(), 204);
  assert.deepEqual(observed, [['510', 'vacancy_unavailable'], ['101', 'clicked']]);
  assert.equal((await basicDelivery).status(), 204);
  assert.equal(traces.filter(([stage]) => stage === 'resume_delivered').length, 1);

  const letterPage = context.waitForEvent('page');
  assert.equal((await request('itmap:hh-extension:open-with-letter', { vacancyID: '202', letter })).opened, true);
  const withLetter = await letterPage;
  await withLetter.waitForURL(vacancyURL('202'), { waitUntil: 'domcontentloaded' });
  assert.equal(await withLetter.locator('#clicks').textContent(), '0');
  await withLetter.locator('#apply').click();
  await withLetter.waitForFunction((text) => document.querySelector('textarea')?.value === text, letter);
  assert.equal(await withLetter.locator('#expand').count(), 0);
  assert.equal(await withLetter.locator('#sent').textContent(), '0');
  for (const id of ['303', '404']) {
    const tab = context.waitForEvent('page');
    assert.equal((await request('itmap:hh-extension:start-with-letter', { vacancyID: id, commandID, letter })).opened, true);
    const hh = await tab;
    await hh.waitForURL(vacancyURL(id), { waitUntil: 'domcontentloaded' });
    await hh.waitForFunction(() => document.querySelector('#clicks')?.textContent === '1');
    if (id === '303') {
      await hh.waitForFunction(() => document.querySelector('#sent')?.textContent === '1');
      assert.equal(await hh.locator('textarea').inputValue(), letter);
      assert.equal(await hh.evaluate(() => Boolean(window.unexpectedClick)), false);
    } else {
      assert.equal(await hh.locator('dialog').isVisible(), false);
      assert.equal(await hh.locator('#sent').textContent(), '0');
    }
  }
  for (const [id, expectedLetter, sent] of [
    ['507', letter, '1'],
    ['508', '', '0'],
    ['509', 'Мой текст', '0'],
  ]) {
    const tab = context.waitForEvent('page');
    assert.equal((await request('itmap:hh-extension:start-with-letter', { vacancyID: id, commandID, letter })).opened, true);
    const hh = await tab;
    await hh.waitForURL(vacancyURL(id));
    await hh.locator('dialog').waitFor({ state: 'visible' });
    await hh.waitForFunction((count) => document.querySelector('#sent')?.textContent === count, sent);
    assert.equal(await hh.locator('textarea').inputValue(), expectedLetter);
    assert.equal(await hh.evaluate(() => Boolean(window.generated)), false);
    assert.equal(await hh.locator('#sent').textContent(), sent);
  }
  assert.equal(traces.filter(([stage]) => stage === 'application_letter_submit_clicked').length, 1);
  const bundled = await build({
    entryPoints: [new URL('./questions.ts', import.meta.url).pathname],
    write: false,
    bundle: true,
    format: 'esm',
  });
  const { questionnaire } = await import('data:text/javascript;base64,' + Buffer.from(bundled.outputFiles[0].text).toString('base64'));
  const questionPage = await context.newPage();
  await questionPage.route(vacancyURL('506'), (route) => route.fulfill({
    contentType: 'text/html; charset=utf-8',
    body: `<form><h2>Вопросы работодателя</h2>
      <label>Ожидания по зарплате <input type="number"></label>
      <label>Когда готовы начать? <textarea></textarea></label>
      <label>Город <input value="Москва"></label>
      <button type="submit">Отправить</button>
      </form>`,
  }));
  await questionPage.goto(vacancyURL('506'));
  const scan = await questionPage.evaluate(questionnaire, '506');
  assert.deepEqual(scan.questions, ['Ожидания по зарплате', 'Когда готовы начать?', 'Город']);
  const fill = await questionPage.evaluate(
    ({ fn, questions }) => (0, eval)('(' + fn + ')')('506', questions, [
      { index: 0, answer: '200000', needsReview: false },
      { index: 1, answer: 'Через неделю', needsReview: true },
      { index: 2, answer: 'Казань', needsReview: false },
    ]),
    { fn: questionnaire.toString(), questions: scan.questions },
  );
  assert.equal(fill.filled, 1);
  assert.equal(await questionPage.locator('input[type="number"]').inputValue(), '200000');
  assert.equal(await questionPage.locator('textarea').inputValue(), '');
  assert.equal(await questionPage.locator('input').last().inputValue(), 'Москва');
  assert.deepEqual(fill.issues, [{question:2,reason:'model_requests_review'},{question:3,reason:'field_already_filled'}]);
  const options = Array.from({length:5}, (_,i) => 'Option ' + i + ' ' + 'x'.repeat(300));
  await questionPage.setContent(`<form><h2>Ответьте на вопросы</h2>
    <label>${'q'.repeat(10001)}<textarea></textarea></label>
    <div><p>Опыт работы с корпоративными системами?</p>
    <div>${options.map((name,i)=>`<label><input type="radio" name="experience" value="${i}">${name}</label>`).join('')}</div></div>
    <label>Доступность<textarea></textarea></label></form>`);
  const longScan=await questionPage.evaluate(questionnaire,'506');
  assert.equal(longScan.questions.length,2);
  assert.ok(longScan.questions[0].length>1200);
  assert.equal(longScan.manual,true);
  const partial=await questionPage.evaluate(({fn,questions,answer})=>(0,eval)('('+fn+')')('506',questions,[
    {index:0,answer,needsReview:false},{index:1,answer:'',needsReview:true}
  ]),{fn:questionnaire.toString(),questions:longScan.questions,answer:options[3]});
  assert.equal(partial.filled,1);
  assert.equal(partial.manual,true);
  assert.deepEqual(partial.issues,[{question:1,reason:'question_too_long'},{question:3,reason:'model_requests_review'}]);
  assert.equal(await questionPage.locator('input:checked').getAttribute('value'),'3');
  await questionPage.setContent(`<form onsubmit="window.submitted = true; return false">
    <h1>Отклик на вакансию</h1>
    <h2>Ответьте на вопросы</h2>
    <div>
      <p>Подходит ли вам офисный формат?</p>
      <div>
        <label><input type="radio" name="office" value="1"> Да</label>
        <label><input type="radio" name="office" value="2"> Нет</label>
      </div>
    </div>
    <div>
      <p>Какие у вас зарплатные ожидания?</p>
      <textarea placeholder="Писать тут"></textarea>
    </div>
    <h2>Резюме для отклика</h2>
    <label>Сопроводительное письмо <textarea required name="letter"></textarea></label>
    <button type="submit">Откликнуться</button>
  </form>`);
  const mixedScan = await questionPage.evaluate(questionnaire, '506');
  assert.deepEqual(mixedScan.questions, [
    'Подходит ли вам офисный формат?\nВарианты ответа (верни точный текст одного варианта): ["Да","Нет"]',
    'Какие у вас зарплатные ожидания?',
  ]);
  const fillMixed = (answers) => questionPage.evaluate(
    ({ fn, questions, answers }) => (0, eval)('(' + fn + ')')('506', questions, answers),
    { fn: questionnaire.toString(), questions: mixedScan.questions, answers },
  );
  assert.equal((await fillMixed([{ index: 0, answer: 'Да, подходит', needsReview: false }])).filled, 0);
  assert.equal((await fillMixed([{ index: 0, answer: 'Нет', needsReview: true }])).filled, 0);
  assert.equal(await questionPage.locator('input[type="radio"]:checked').count(), 0);
  const answers = [
    { index: 0, answer: 'Да', needsReview: false },
    { index: 1, answer: '200000 до вычета налогов', needsReview: false },
  ];
  assert.equal((await fillMixed(answers)).filled, 2);
  assert.equal(await questionPage.locator('input[value="1"]').isChecked(), true);
  assert.equal(await questionPage.locator('textarea').first().inputValue(), answers[1].answer);
  assert.equal((await fillMixed([{ index: 0, answer: 'Нет', needsReview: false }])).filled, 0);
  assert.equal(await questionPage.locator('input[value="1"]').isChecked(), true);
  assert.equal(await questionPage.locator('textarea[name="letter"]').inputValue(), '');
  const letterBundle = await build({
    entryPoints: [new URL('./letter.ts', import.meta.url).pathname],
    bundle: true, write: false, format: 'esm',
  });
  const { fillLetter } = await import('data:text/javascript;base64,' + Buffer.from(letterBundle.outputFiles[0].text).toString('base64'));
  assert.equal(await questionPage.evaluate((fn) => (0, eval)('(' + fn + ')')('506', 'Готовое письмо'), fillLetter.toString()), 'filled');
  assert.equal(await questionPage.locator('textarea[name="letter"]').inputValue(), 'Готовое письмо');
  assert.equal(await questionPage.evaluate(() => Boolean(window.submitted)), false);
  await questionPage.setContent(`<main>
    <h1>Отклик на вакансию</h1>
    <h2>Ответьте на вопросы</h2>
    <section>
      <h3>Укажите ваши ожидания по оплате.</h3>
      <div aria-hidden="true"></div>
      <textarea aria-label="Писать тут"></textarea>
    </section>
    <h2>Резюме для отклика</h2>
    <textarea name="letter" aria-label="Сопроводительное письмо"></textarea>
  </main>`);
  const single = await questionPage.evaluate(questionnaire, '506');
  assert.deepEqual(single.questions, ['Укажите ваши ожидания по оплате.']);
  assert.equal((await fillMixed(answers)).filled, 0);
  const singleFill = await questionPage.evaluate(
    ({ fn, questions }) => (0, eval)('(' + fn + ')')('506', questions, [
      { index: 0, answer: '200000', needsReview: false },
    ]),
    { fn: questionnaire.toString(), questions: single.questions },
  );
  assert.equal(singleFill.filled, 1);
  assert.equal(await questionPage.locator('textarea').first().inputValue(), '200000');
  assert.equal(await questionPage.locator('textarea[name="letter"]').inputValue(), '');
  await questionPage.setContent(`<main>
    <header><input type="text" value="private-header"></header>
    <h1>Отклик на вакансию</h1>
    <h2>Ответьте на вопросы</h2>
    <fieldset><legend>Настоящим подтверждаю достоверность сведений.</legend>
      <label><input type="checkbox" name="agree" value="private-option">Да</label>
      <label><input type="checkbox" name="agree" value="private-option">Нет</label>
    </fieldset>
    <h2>Резюме для отклика</h2>
    <textarea name="letter">private-letter</textarea>
    <a href="https://example.org/private-link">private-label</a>
    <footer><textarea>private-footer</textarea></footer>
  </main>`);
  const manual = await questionPage.evaluate(questionnaire, '506');
  assert.deepEqual(manual.questions, [
    'Настоящим подтверждаю достоверность сведений.\nВарианты ответа (верни точный текст одного варианта): ["Да","Нет"]',
  ]);
  const confirmationWithoutEvidence = await questionPage.evaluate(
    ({ fn, questions }) => (0, eval)('(' + fn + ')')('506', questions, [{ index: 0, answer: '', needsReview: true }]),
    { fn: questionnaire.toString(), questions: manual.questions },
  );
  assert.equal(confirmationWithoutEvidence.filled, 0);
  assert.equal(await questionPage.locator('input:checked').count(), 0);
  const snapshotBundle = await build({
    entryPoints: [new URL('./questionnaire-snapshot.ts', import.meta.url).pathname],
    bundle: true, write: false, format: 'esm',
  });
  const { questionnaireSnapshot } = await import('data:text/javascript;base64,' + Buffer.from(snapshotBundle.outputFiles[0].text).toString('base64'));
  const snapshot = await questionPage.evaluate(questionnaireSnapshot);
  assert.match(snapshot, /type="checkbox"/);
  assert.match(snapshot, /name="letter"/);
  assert.doesNotMatch(snapshot, /private-|<header|<footer|https:\/\//);
  await questionPage.setContent(`<form>
    <h2>Ответьте на вопросы</h2>
    <input type="hidden" name="technical">
    <div>
      <div><div>Укажите ожидаемую зарплату.</div></div>
      <div></div>
      <div><div><div><textarea aria-labelledby="salary-label"></textarea><div>Писать тут</div>
        <label id="salary-label">Писать тут</label></div></div></div>
    </div>
    <div>
      <div><div>Вам подходит гибридный график?<br>Два дня в офисе.</div></div>
      <div></div>
      <div>
        <label><span><input type="checkbox" name="office"></span><span>Да</span></label>
        <label><span><input type="checkbox" name="office"></span><span>Нет</span></label>
      </div>
    </div>
    <div>
      <div><div>Подходит ли вам работа в Москве?</div></div>
      <div></div>
      <div>
        <label><input type="radio" name="city">Да</label>
        <label><input type="radio" name="city">Нет</label>
        <label><input type="radio" name="city">Свой вариант</label>
        <label><input type="radio" name="city">Свой вариант</label>
      </div>
      <textarea hidden></textarea>
    </div>
    <h2>Резюме для отклика</h2>
    <textarea name="letter" aria-label="Сопроводительное письмо"></textarea>
    <button type="submit">Откликнуться</button>
  </form>`);
  const threeQuestions = await questionPage.evaluate(questionnaire, '506');
  assert.deepEqual(threeQuestions.questions, [
    'Укажите ожидаемую зарплату.',
    'Вам подходит гибридный график? Два дня в офисе.\nВарианты ответа (верни точный текст одного варианта): ["Да","Нет"]',
    'Подходит ли вам работа в Москве?\nВарианты ответа (верни точный текст одного варианта): ["Да","Нет"]',
  ]);
  const answerThree = (answers) => questionPage.evaluate(
    ({ fn, questions, answers }) => (0, eval)('(' + fn + ')')('506', questions, answers),
    { fn: questionnaire.toString(), questions: threeQuestions.questions, answers },
  );
  assert.equal((await answerThree([{ index: 2, answer: 'Свой вариант', needsReview: false }])).filled, 0);
  assert.equal((await answerThree([
    { index: 0, answer: '200000', needsReview: false },
    { index: 1, answer: 'Да', needsReview: false },
    { index: 2, answer: 'Нет', needsReview: false },
  ])).filled, 3);
  assert.deepEqual(await questionPage.locator('input:checked').evaluateAll((fields) => fields.map((field) => field.labels[0].textContent)), ['Да', 'Нет']);
  assert.equal(await questionPage.locator('textarea[name="letter"]').inputValue(), '');
  assert.ok(traces.some(([stage]) => stage === 'worker_received'));
  assert.ok(traces.some(([stage]) => stage === 'ready_to_click'));
  const worker = extensionWorker;
  const version = await worker.evaluate(() => chrome.runtime.getManifest().version);
  assert.ok(traces.some(([stage, loggedVersion]) => stage === 'bridge_received' && loggedVersion === version));
  const autoTabPromise = context.waitForEvent('page');
  assert.equal((await request('itmap:hh-extension:start-application', { vacancyID: '511', commandID })).opened, true);
  const autoTab = await autoTabPromise;
  await autoTab.waitForURL(autoResponseURL);
  await autoTab.waitForFunction(() => document.querySelector('input[type=checkbox]')?.checked === true);
  assert.equal(draftRequests, 1);
  assert.equal(await autoTab.evaluate(() => Boolean(window.submitted)), false);
  confirmAccuracy = false;
  const declinedTabPromise = context.waitForEvent('page');
  assert.equal((await request('itmap:hh-extension:start-application', { vacancyID: '511', commandID })).opened, true);
  const declinedTab = await declinedTabPromise;
  await declinedTab.waitForURL(autoResponseURL);
  await declinedTab.waitForEvent('console', { predicate: (message) => message.text().includes('model_requests_review') });
  assert.equal(await declinedTab.locator('input:checked').count(), 0);
  assert.equal(draftRequests, 2);


  const responseURL = 'https://hh.ru/applicant/vacancy_response?vacancyId=506&hhtmFrom=vacancy';
  await questionPage.route(responseURL, (route) => route.fulfill({
    contentType: 'text/html; charset=utf-8',
    body: `<main><h1>Отклик на вакансию</h1><form>
      <h2>Ответьте на вопросы</h2>
      <input id="login-marker" autocomplete="current-password">
      <div><div>${salaryQuestion}</div><div><textarea name="field-7" aria-labelledby="salary-placeholder"></textarea>
        <label id="salary-placeholder">Писать тут</label></div></div>
      <h2>Резюме для отклика</h2>
      <textarea name="letter"></textarea>
      <button type="button" onclick="window.submitted = true">Откликнуться</button>
    </form></main>`,
  }));
  await questionPage.goto(responseURL);
  const history = await context.newPage();
  await history.goto('https://hh.ru/applicant/negotiations');
  await history.evaluate(()=>document.querySelector('a').setAttribute('data-qa','vacancy-private-person-123'));
  const reportPopup=await context.newPage();
  await reportPopup.exposeFunction('runOnHistory',async({source,args})=>[{
    result:await history.evaluate(({source,args})=>(0,eval)('('+source+')')(...args),{source,args}),
  }]);
  await history.bringToFront();
  const tabId=await worker.evaluate(async()=> (await chrome.tabs.query({active:true,currentWindow:true}))[0]?.id);
  assert.ok(tabId);
  await reportPopup.addInitScript((id)=>{
    chrome.tabs.query=async()=>[{id,url:'https://hh.ru/applicant/negotiations'}];
    chrome.scripting.executeScript=({func,args})=>window.runOnHistory({source:func.toString(),args});
    Object.defineProperty(navigator,'clipboard',{value:{writeText:async value=>{window.reportJSON=value;}}});
  },tabId);
  await reportPopup.goto(new URL('popup.html',worker.url()).href);
  await reportPopup.locator('#copy-responses').click({timeout:5000});
  await reportPopup.waitForFunction(()=>window.reportJSON);
  const json=await reportPopup.evaluate(()=>window.reportJSON);
  assert.equal(JSON.parse(json).counts['vacancy-link'],2);
  assert.equal(JSON.parse(json).counts['known-status'],2);
  assert.doesNotMatch(json,/814|815|Demo|private|123|Отказ|Просмотрен|https|hh\.ru/);
  assert.equal(JSON.parse(json).check.recognized,0);
  await history.evaluate(()=>{document.querySelector('main').innerHTML='<article><mark>Отказ: не подошли</mark><span class="status-icon"></span><a href="/vacancy/889">Demo</a></article>';});
  await reportPopup.evaluate(()=>{window.reportJSON='';});
  await reportPopup.locator('#copy-responses').click();
  await reportPopup.waitForFunction(()=>window.reportJSON);
  assert.deepEqual(await reportPopup.evaluate(()=>JSON.parse(window.reportJSON).check),{vacancies:1,recognized:1,refusals:1,refusalTexts:1,noRowMarker:1,byElement:1});
  // Подпись и вложенный блок вакансии находятся в разных частях карточки.
  await history.evaluate(()=>{
    document.querySelector('main').innerHTML='<div role="tablist"><button>Отказ</button></div>'+Array.from({length:20},(_,i)=>
      '<div data-qa="negotiations-item"><header><i>'+(i<7?'Отказ: не подошли':'Ожидание: ответ')+'</i></header><div><section><li><a href="/vacancy/'+(3000+i)+'">Demo</a><span data-qa="negotiation-employer">CI</span></li></section></div></div>'
    ).join('');
  });
  const inspectHistory=async()=>{
    await reportPopup.evaluate(()=>{window.reportJSON='';});
    await reportPopup.locator('#copy-responses').click();
    await reportPopup.waitForFunction(()=>window.reportJSON);
    return reportPopup.evaluate(()=>JSON.parse(window.reportJSON).check);
  };
  assert.deepEqual(await inspectHistory(),{vacancies:20,recognized:20,refusals:7,refusalTexts:8,byText:20,excluded:1});
  await history.evaluate(()=>{
    document.querySelector('main').innerHTML='<div data-qa="negotiations-item"><i>Отказ</i><a href="/vacancy/3001">Demo</a><a href="/vacancy/3002">Demo</a></div><div data-qa="negotiations-item"><i>Отказ</i><i>Приглашение</i><a href="/vacancy/3003">Demo</a></div>';
  });
  const ambiguous=await inspectHistory();
  assert.equal(ambiguous.recognized,0);
  assert.equal(ambiguous.ambiguous,1);
  assert.equal(ambiguous.multipleVacancies,1);
  assert.equal(imports.length,78);
  await reportPopup.close();
  await history.close();
  const popup = await context.newPage();
  await popup.exposeFunction('executeOnQuestionPage', async ({ source, args }) => [{
    documentId: 'question-fixture',
    result: await questionPage.evaluate(({ source, args }) => (0, eval)('(' + source + ')')(...args), { source, args }),
  }]);
  await popup.addInitScript((url) => {
    const query = chrome.tabs.query.bind(chrome.tabs);
    chrome.tabs.query = (options) => options.active ? Promise.resolve([{ id: 99, url }]) : query(options);
    chrome.scripting.executeScript = ({ func, args }) => window.executeOnQuestionPage({ source: func.toString(), args });
  }, questionPage.url());
  await popup.goto(new URL('popup.html', worker.url()).href);
  await popup.waitForFunction((expected) => document.querySelector('#version')?.textContent === expected, 'Версия ' + version, { timeout: 5000 });
  assert.equal(await popup.locator('#version').textContent(), 'Версия ' + version);
  await popup.waitForFunction(() => document.querySelector('#status')?.textContent.includes('Анкета отклика открыта'));
  assert.equal(await popup.locator('#draft-questions').isVisible(), true);
  assert.equal(draftRequests, 2);
  await popup.locator('#draft-questions').click();
  await popup.waitForFunction(() => document.querySelector('#status')?.textContent.includes('не найдены'));
  await questionPage.locator('#login-marker').evaluate((element) => element.remove());
  await popup.locator('#draft-questions').click();
  await popup.waitForFunction(() => document.querySelector('#status')?.textContent.includes('Заполнено 1 из 1'));
  assert.equal(await questionPage.locator('textarea[name="field-7"]').inputValue(), '250 000 рублей на руки');
  assert.equal(draftRequests, 3);
  assert.equal(await questionPage.locator('textarea[name="letter"]').inputValue(), '');
  assert.equal(await questionPage.evaluate(() => Boolean(window.submitted)), false);
  assert.deepEqual((await questionPage.evaluate(questionnaire, '507')).questions, []);
  await questionPage.evaluate(() => history.replaceState(null, '', location.href + '&vacancyId=506'));
  assert.deepEqual((await questionPage.evaluate(questionnaire, '506')).questions, []);
  assert.equal(await popup.locator('#focus-apply').count(), 0);
  for (const [vacancyID, mode] of [['512', 'plain'], ['513', 'letter'], ['514', 'unsupported']]) {
    const url = 'https://hh.ru/applicant/vacancy_response?vacancyId=' + vacancyID;
    await context.route(vacancyURL(vacancyID), (route) => route.fulfill({
      contentType: 'text/html; charset=utf-8',
      body: `<button data-qa="vacancy-response-link-top" onclick="location.href='${url}'">Откликнуться</button>`,
    }));
    await context.route(url, (route) => route.fulfill({
      contentType: 'text/html; charset=utf-8',
      body: `<main><h1>Отклик на вакансию</h1><form>
        <h2>Ответьте на вопросы</h2>
        <div><div>${salaryQuestion}</div><div><textarea name="answer" required></textarea></div></div>
        ${mode === 'unsupported' ? '<label>Город <select><option>Москва</option></select></label>' : ''}
        <h2>Резюме для отклика</h2>
        <div role="button" data-qa="vacancy-response-letter-toggle">Сопроводительное письмо Добавить</div>
        <button type="submit" data-qa="vacancy-response-submit-popup" disabled><span>Откликнуться</span></button>
        </form><button type="submit" onclick="window.unexpectedClick = true">Откликнуться</button></main>
        <script>
          const form = document.querySelector('form');
          form.querySelector('[role=button]').onclick = (event) => {
            const field = document.createElement('textarea');
            field.name = 'letter';
            event.currentTarget.replaceWith(field);
          };
          form.elements.answer.oninput = () => setTimeout(() => { form.querySelector('button').disabled = false; }, 250);
          form.onsubmit = (event) => {
            event.preventDefault();
            window.submissions = [...(window.submissions || []), Object.fromEntries(new FormData(form))];
          };
        </script>`,
    }));
    const opened = context.waitForEvent('page');
    const command = mode === 'letter' ? 'itmap:hh-extension:start-with-letter' : 'itmap:hh-extension:start-application';
    assert.equal((await request(command, { vacancyID, commandID, ...(mode === 'letter' ? { letter } : {}) })).opened, true);
    const tab = await opened;
    await tab.waitForURL(url);
    const submitted = mode !== 'unsupported';
    if (submitted) await tab.waitForFunction(() => window.submissions?.length === 1);
    else await tab.waitForFunction(() => document.querySelector('form button')?.disabled === false);
    assert.deepEqual(await tab.evaluate(() => window.submissions ?? []), submitted
      ? [{ answer: '250 000 рублей на руки', ...(mode === 'letter' ? { letter } : {}) }] : []);
    assert.equal(await tab.evaluate(() => Boolean(window.unexpectedClick)), false);
    if (submitted) {
      const beforeReload = draftRequests;
      await tab.reload();
      assert.deepEqual(await tab.evaluate(() => window.submissions ?? []), []);
      assert.equal(draftRequests, beforeReload);
    }
  }
  const [download] = await Promise.all([
    popup.waitForEvent('download'),
    popup.locator('#download-diagnostics').click(),
  ]);
  assert.equal(download.suggestedFilename(), 'itmap-hh-diagnostics.json');
  const rawReport = await readFile(await download.path(), 'utf8');
  const report = JSON.parse(rawReport);
  assert.equal(report.extensionVersion, version);
  assert.equal(report.questionnaire.model, 'ci-model');
  assert.ok(!rawReport.includes(salaryQuestion));
  assert.ok(report.itmapTabs.includes('connected'));
  assert.ok(report.events.some(({ stage }) => stage === 'worker_ping_received'));
  assert.ok(report.events.some(({ stage }) => stage === 'auto_questions_received'));
  assert.ok(report.events.some(({ stage }) => stage === 'auto_questions_filled'));
  assert.ok(report.events.some(({ stage }) => stage === 'model_requests_review'));
  assert.equal(report.events.filter(({ stage }) => stage === 'questionnaire_submit_clicked').length, 2);
  assert.ok(report.events.some(({ stage, commandId }) => stage === 'worker_received' && commandId === commandID));
  assert.ok(report.events.every((event) => Object.keys(event).every((key) =>
    ['at', 'version', 'stage', 'commandId'].includes(key))));
  assert.ok(!rawReport.includes('hh.ru') && !rawReport.includes('250 000 рублей на руки'));

  console.log('Chromium: connection, application, automatic letter fill and questionnaire submission passed');
} finally {
  await context?.close();
  await rm(profile, { recursive: true, force: true });
}
