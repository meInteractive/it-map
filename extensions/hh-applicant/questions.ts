export type QuestionDraft = { index: number; answer: string; needsReview: boolean; reason?: string };

// Chrome serializes this function for execution in the open vacancy document.
export function questionnaire(id: string, expected?: string[], drafts?: QuestionDraft[], quiet = false, onStage?: (stage: string) => void,
  onReady?: (form: HTMLFormElement) => void) {
  const issues: {question: number; reason: string}[] = [];
  const numbers: number[] = [];
  const phase = expected ? 'fill' : 'scan';
  const trace = (stage: string, details: Record<string, string | number | boolean> = {}) => {
    if (typeof details.index === 'number') issues.push({ question: numbers[details.index] ?? details.index + 1, reason: stage });
    onStage?.(stage);
    if (!quiet) console.info('[IT Map HH анкета]', { phase, stage, ...details });
  };
  const unavailable = (reason: string, details?: Record<string, string | number | boolean>) => {
    trace(reason, details);
    return { questions: [], filled: 0, manual: false, issues, numbers };
  };
  const vacancyPage = ['/vacancy/' + id, '/vacancy/' + id + '/'].includes(location.pathname);
  const responseIDs = new URLSearchParams(location.search).getAll('vacancyId');
  const responsePage = /^\/applicant\/vacancy_response\/?$/.test(location.pathname) &&
    responseIDs.length === 1 && responseIDs[0] === id;
  if (location.origin !== 'https://hh.ru' || !/^[1-9][0-9]{0,11}$/.test(id) || (!vacancyPage && !responsePage)) {
    return unavailable('wrong_vacancy');
  }
  const visible = (element: Element) => element.getClientRects().length > 0;
  if (Array.from(document.querySelectorAll('[data-qa*="captcha"],input[name="captcha"],input[autocomplete="one-time-code"],input[autocomplete="current-password"]')).some(visible)) {
    return unavailable('login_or_challenge');
  }
  const normalize = (value: string) => value.trim().replace(/\s+/g, ' ');
  const headingSelector = 'h1,h2,h3,h4,[role="heading"]';
  const isQuestionHeading = (heading: Element) => visible(heading) &&
    /^(вопросы работодателя|вопросы от работодателя|анкета соискателя|ответьте на вопросы(?: работодателя)?)$/i.test(normalize(heading.textContent ?? ''));
  const isAfter = (element: Element, reference: Element) =>
    Boolean(reference.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING);
  const isBoundary = (element: Element) => visible(element) &&
    /^(резюме для отклика|сопроводительное письмо)$/i.test(normalize(element.textContent ?? ''));
  const headings = Array.from(document.querySelectorAll(headingSelector));
  const questionHeadings = headings.filter(isQuestionHeading);
  if (questionHeadings.length !== 1) return unavailable('question_heading_count', { count: questionHeadings.length, headings: headings.length });
  const [heading] = questionHeadings;
  let container = heading.closest('form,[role="form"],[role="dialog"],dialog[open]');
  if (!container) {
    // У полноэкранной анкеты может не быть HTML-формы.
    const title = headings.find((item) => visible(item) && isAfter(heading, item) &&
      /^отклик на вакансию$/i.test(normalize(item.textContent ?? '')));
    const end = headings.find((item) => isAfter(item, heading) && isBoundary(item));
    if (!title || !end) return unavailable('full_page_landmarks_missing', { title: Boolean(title), end: Boolean(end) });
    container = heading.parentElement;
    while (container && (!container.contains(title) || !container.contains(end))) container = container.parentElement;
  }
  const scope = container;
  if (!scope || !visible(scope)) return unavailable('question_container_unavailable');
  const boundary = headings.find((item) => scope.contains(item) && isAfter(item, heading) && isBoundary(item));
  const inQuestions = (element: Element) =>
    Boolean(heading.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING) &&
    (!boundary || Boolean(element.compareDocumentPosition(boundary) & Node.DOCUMENT_POSITION_FOLLOWING));
  const enabled = (element: Element) => !element.matches(':disabled,[aria-disabled="true"]');
  const labelText = (element: Element) => normalize(
    element.getAttribute('aria-labelledby')?.trim().split(/\s+/)
      .map((key) => document.getElementById(key)?.textContent ?? '').join(' ').trim()
    || element.getAttribute('aria-label') || '',
  );
  const labels = (field: HTMLInputElement | HTMLTextAreaElement) =>
    Array.from(field.labels ?? []).filter(visible);
  const controlLabel = (field: HTMLInputElement | HTMLTextAreaElement) =>
    labelText(field) || normalize(labels(field).map((label) => label.textContent ?? '').join(' '));
  const genericLabel = (text: string) => /^(писать тут|введите ответ|ваш ответ)$/i.test(text);
  const precedingPrompt = (element: Element) => {
    for (let current: Element | null = element; current && current !== scope; current = current.parentElement) {
      let previous = current.previousElementSibling;
      while (previous && (!visible(previous) || !normalize(previous.textContent ?? '')) &&
          !previous.matches('input,textarea,button,select') && !previous.querySelector('input,textarea,button,select')) {
        previous = previous.previousElementSibling;
      }
      if (!previous) continue;
      if (!inQuestions(previous) || !visible(previous) ||
          previous.matches('input,textarea,button') ||
          previous.querySelector('input,textarea,button,select,a')) return '';
      if (isQuestionHeading(previous) || isBoundary(previous)) return '';
      const prompt = normalize(previous instanceof HTMLElement ? previous.innerText : previous.textContent ?? '');
      if (genericLabel(prompt)) continue;
      return prompt;
    }
    return '';
  };

  type TextField = { field: HTMLInputElement | HTMLTextAreaElement; question: string; skip?: string };
  type ChoiceField = { field: HTMLInputElement; question: string; options: HTMLInputElement[]; names: string[]; selectable: string[] };
  const fields: (TextField | ChoiceField)[] = [];
  const checkboxCount = Array.from(scope.querySelectorAll('input[type="checkbox"],[role="checkbox"]'))
    .filter((item) => inQuestions(item) && (visible(item) || (item instanceof HTMLInputElement && labels(item).length))).length;
  let manual = false;
  trace('structure', { container: scope.tagName.toLowerCase(), boundary: Boolean(boundary), checkboxes: checkboxCount,
    radio: scope.querySelectorAll('input[type="radio"],[role="radio"]').length,
    textareas: scope.querySelectorAll('textarea').length,
    selects: scope.querySelectorAll('select,[role="combobox"]').length });
  const choices = new Map<string, HTMLInputElement[]>();
  for (const option of scope.querySelectorAll<HTMLInputElement>('input[type="radio"][name],input[type="checkbox"][name]')) {
    const key = option.type + ':' + option.name;
    const group = choices.get(key) ?? [];
    group.push(option);
    choices.set(key, group);
  }

  let handledCheckboxes = 0;
  for (const options of choices.values()) {
    const [first] = options;
    if (!first.name || options.length < 2 || options.some((option) => option.form !== first.form ||
      !inQuestions(option) || (!visible(option) && !labels(option).length))) continue;
    const names = options.map(controlLabel);
    const normalizedNames = names.map((name) => name.toLowerCase());
    const binary = first.type === 'checkbox';
    if (binary && (names.length !== 2 || !normalizedNames.includes('да') || !normalizedNames.includes('нет'))) {
      fields.push({field:first,question:'',skip:'checkbox_group_manual'});
      continue;
    }
    const selectableNames = names.filter((name, index) => name && enabled(options[index]) &&
      normalizedNames.indexOf(normalizedNames[index]) === normalizedNames.lastIndexOf(normalizedNames[index]) &&
      !/^(свой вариант|другое)$/i.test(name));
    if (selectableNames.length < 2) {
      manual = true;
      fields.push({field:first,question:'',skip:'choice_options_ambiguous'});
      continue;
    }
    let group = first.parentElement;
    while (group && group !== scope && !options.every((option) => group!.contains(option))) group = group.parentElement;
    if (!group || group === scope) { fields.push({field:first,question:'',skip:'choice_prompt_missing'}); continue; }
    const legend = group.closest('fieldset,[role="radiogroup"]');
    const prompt = (legend && scope.contains(legend) && (labelText(legend) ||
      normalize(legend.querySelector(':scope > legend')?.textContent ?? ''))) ||
      normalize(Array.from(group.children).find((child) => visible(child) && !child.matches('input,label') &&
        !child.querySelector('input,textarea,button,select,a'))?.textContent ?? '') || precedingPrompt(group);
    if (!prompt) {
      fields.push({field:first,question:'',skip:'choice_prompt_missing'});
      continue;
    }
    if (binary) handledCheckboxes += options.length;
    const selectable = names.map((name) => selectableNames.includes(name) ? name : '');
    fields.push({ field: first, options, names, selectable,
      question: prompt + '\nВарианты ответа (верни точный текст одного варианта): ' + JSON.stringify(selectableNames) });
  }

  manual ||= handledCheckboxes < checkboxCount;
  for (const field of scope.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
    'textarea,input:not([type]),input[type="text"],input[type="number"],input[type="email"],input[type="tel"]',
  )) {
    if (!inQuestions(field) || !visible(field) || field.readOnly || !enabled(field) ||
      field.matches('[name="letter"],[data-qa="vacancy-response-popup-form-letter-input"],[placeholder="Сопроводительное письмо" i]')) continue;
    const label = controlLabel(field);
    const question = label && !genericLabel(label) ? label : precedingPrompt(field);
    if (!question) fields.push({field,question:'',skip:'text_prompt_missing'});
    else if (!/^сопроводительное письмо$/i.test(question)) fields.push({ field, question });
  }
  fields.sort((a, b) => a.field.compareDocumentPosition(b.field) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1);
  // Нумерация диагностики относится к исходной форме, даже если часть полей пропущена.
  const original = fields.splice(0);
  const seen = new Set<string>();
  const repeated = new Set<string>();
  for (const {question} of original) {
    if (seen.has(question)) repeated.add(question);
    seen.add(question);
  }
  original.forEach((field, i) => {
    const reason = 'skip' in field && field.skip ? field.skip : Array.from(field.question).length > 10000 ? 'question_too_long'
      : repeated.has(field.question) || fields.length >= 20 ? 'duplicate_or_too_many_questions' : '';
    if (reason) {
      manual = true;
      issues.push({question: i+1, reason});
      trace(reason);
    } else {
      fields.push(field);
      numbers.push(i+1);
    }
  });

  const questions = fields.map(({ question }) => question);

  trace('questions_recognized', { count: questions.length, manual });
  if (!expected || !drafts) return { questions, filled: 0, manual, issues, numbers };
  if (expected.length !== questions.length || expected.some((question, index) => questions[index] !== question)) {
    trace('questions_changed', { expected: expected.length, current: questions.length });
    return { questions, filled: 0, manual, issues, numbers };
  }

  if (onReady) {
    const known = new Set<Element>(fields.flatMap((item) => 'options' in item ? item.options : [item.field]));
    const unknown = Array.from(scope.querySelectorAll(
      'input:not([type="hidden"]):not([type="submit"]):not([type="button"]),textarea,select,[contenteditable="true"],[role="combobox"],[role="checkbox"],[role="radio"]',
    )).some((control) => inQuestions(control) && visible(control) && !known.has(control) &&
      !control.matches('[name="letter"],[data-qa="vacancy-response-popup-form-letter-input"],[placeholder="Сопроводительное письмо" i],[aria-label="Сопроводительное письмо" i]'));
    const matches = fields.every((item, index) => {
      const answers = drafts.filter((draft) => draft.index === index);
      if (answers.length !== 1 || answers[0].needsReview || !answers[0].answer?.trim()) return false;
      const { answer } = answers[0];
      if (!('options' in item)) return item.field.value === answer;
      const checked = item.options.filter((option) => option.checked);
      return checked.length === 1 && controlLabel(checked[0]).toLowerCase() === normalize(answer).toLowerCase();
    });
    if (responsePage && scope instanceof HTMLFormElement && fields.length > 0 && drafts.length === fields.length &&
        !manual && !unknown && matches) onReady(scope);
    return { questions, filled: 0, manual, issues, numbers };
  }

  let filled = 0;
  for (const draft of drafts) {
    const item = fields[draft.index];
    if (!item || draft.needsReview || !draft.answer) {
      trace(!item ? 'unknown_question_index' : draft.needsReview ? (draft.reason || 'model_requests_review') : 'empty_model_answer', { index: draft.index });
      continue;
    }
    if ('options' in item) {
      const answer = normalize(draft.answer).toLowerCase();
      const index = item.selectable.findIndex((name) => name && name.toLowerCase() === answer);
      const option = item.options[index];
      if (!option) {
        trace('answer_does_not_match_option', { index: draft.index, options: item.options.length });
        continue;
      }
      if (!enabled(option) || item.options.some((radio, index) => radio.checked || !radio.isConnected ||
        (!visible(radio) && !labels(radio).length) || controlLabel(radio) !== item.names[index])) {
        trace('choice_already_selected_or_unavailable', { index: draft.index });
        continue;
      }
      option.click();
      if (option.checked) filled++;
      else trace('choice_rejected_by_form', { index: draft.index });
      continue;
    }
    if (item.field.value || !item.field.isConnected || !visible(item.field) ||
        item.field.readOnly || !enabled(item.field)) {
      trace(item.field.value ? 'field_already_filled' : 'field_unavailable', { index: draft.index });
      continue;
    }
    const field = item.field;
    if (field.maxLength >= 0 && draft.answer.length > field.maxLength) {
      trace('answer_exceeds_field_limit', { index: draft.index });
      continue;
    }
    const prototype = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    const write = Object.getOwnPropertyDescriptor(prototype, 'value')?.set;
    if (!write) { trace('field_unavailable', {index: draft.index}); continue; }
    write.call(field, draft.answer);
    if (field.value !== draft.answer || !field.checkValidity()) {
      write.call(field, '');
      trace('answer_rejected_by_field', { index: draft.index });
      continue;
    }
    field.dispatchEvent(new Event('input', { bubbles: true }));
    filled++;
  }
  for (let index = 0; index < fields.length; index++) {
    if (!drafts.some((draft) => draft.index === index)) trace('missing_answer', {index});
  }
  trace('fill_complete', { drafts: drafts.length, filled, manual });
  return { questions, filled, manual, issues, numbers };
}
