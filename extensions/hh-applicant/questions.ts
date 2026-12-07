export type QuestionDraft = { index: number; answer: string; needsReview: boolean };

// Chrome serializes this function for execution in the open vacancy document.
export function questionnaire(id: string, expected?: string[], drafts?: QuestionDraft[]) {
  if (location.origin !== 'https://hh.ru' || !['/vacancy/' + id, '/vacancy/' + id + '/'].includes(location.pathname)) {
    return { questions: [], filled: 0 };
  }
  const visible = (element: Element) => element.getClientRects().length > 0;
  if (Array.from(document.querySelectorAll('[data-qa*="captcha"],input[name="captcha"],input[autocomplete="one-time-code"],input[autocomplete="current-password"]')).some(visible)) {
    return { questions: [], filled: 0 };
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
  if (questionHeadings.length !== 1) return { questions: [], filled: 0 };
  const [heading] = questionHeadings;
  let container = heading.closest('form,[role="form"],[role="dialog"],dialog[open]');
  if (!container) {
    // У полноэкранной анкеты может не быть HTML-формы.
    const title = headings.find((item) => visible(item) && isAfter(heading, item) &&
      /^отклик на вакансию$/i.test(normalize(item.textContent ?? '')));
    const end = headings.find((item) => isAfter(item, heading) && isBoundary(item));
    if (!title || !end) return { questions: [], filled: 0 };
    container = heading.parentElement;
    while (container && (!container.contains(title) || !container.contains(end))) container = container.parentElement;
  }
  const scope = container;
  if (!scope || !visible(scope)) return { questions: [], filled: 0 };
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
      return normalize(previous.textContent ?? '');
    }
    return '';
  };

  type TextField = { field: HTMLInputElement | HTMLTextAreaElement; question: string };
  type ChoiceField = { field: HTMLInputElement; question: string; options: HTMLInputElement[]; names: string[] };
  const fields: (TextField | ChoiceField)[] = [];
  const radios = new Map<string, HTMLInputElement[]>();
  for (const radio of scope.querySelectorAll<HTMLInputElement>('input[type="radio"][name]')) {
    const group = radios.get(radio.name) ?? [];
    group.push(radio);
    radios.set(radio.name, group);
  }

  for (const [name, options] of radios) {
    const [first] = options;
    if (!name || options.length < 2 || options.some((option) => option.form !== first.form ||
      !inQuestions(option) || !enabled(option) || (!visible(option) && !labels(option).length))) continue;
    const names = options.map(controlLabel);
    if (names.some((name) => !name) || new Set(names.map((name) => name.toLowerCase())).size !== names.length) continue;
    let group = first.parentElement;
    while (group && group !== scope && !options.every((option) => group!.contains(option))) group = group.parentElement;
    if (!group || group === scope) continue;
    const legend = group.closest('fieldset,[role="radiogroup"]');
    const prompt = (legend && scope.contains(legend) && (labelText(legend) ||
      normalize(legend.querySelector(':scope > legend')?.textContent ?? ''))) ||
      normalize(Array.from(group.children).find((child) => visible(child) && !child.matches('input,label') &&
        !child.querySelector('input,textarea,button,select,a'))?.textContent ?? '') || precedingPrompt(group);
    if (!prompt) continue;
    fields.push({ field: first, options, names, question: prompt + '\nВарианты ответа (верни точный текст одного варианта): ' + JSON.stringify(names) });
  }

  for (const field of scope.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
    'textarea,input:not([type]),input[type="text"],input[type="number"],input[type="email"],input[type="tel"]',
  )) {
    if (!inQuestions(field) || !visible(field) || field.readOnly || !enabled(field) ||
      field.matches('[name="letter"],[data-qa="vacancy-response-popup-form-letter-input"]')) continue;
    const label = controlLabel(field);
    const question = label && !/^(писать тут|введите ответ|ваш ответ)$/i.test(label) ? label : precedingPrompt(field);
    if (question && !/^сопроводительное письмо$/i.test(question)) fields.push({ field, question });
  }
  fields.sort((a, b) => a.field.compareDocumentPosition(b.field) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1);
  if (fields.some(({ question }) => question.length > 1200)) return { questions: [], filled: 0 };

  const questions = fields.map(({ question }) => question);
  if (questions.length > 20 || new Set(questions).size !== questions.length) return { questions: [], filled: 0 };
  if (!expected || !drafts || expected.length !== questions.length ||
      expected.some((question, index) => questions[index] !== question)) return { questions, filled: 0 };

  let filled = 0;
  for (const draft of drafts) {
    const item = fields[draft.index];
    if (!item || draft.needsReview || !draft.answer) continue;
    if ('options' in item) {
      const index = item.names.findIndex((name) => name.toLowerCase() === normalize(draft.answer).toLowerCase());
      const option = item.options[index];
      if (!option || item.options.some((radio, index) => radio.checked || !radio.isConnected || !enabled(radio) ||
        (!visible(radio) && !labels(radio).length) || controlLabel(radio) !== item.names[index])) continue;
      option.click();
      if (option.checked) filled++;
      continue;
    }
    if (item.field.value || !item.field.isConnected || !visible(item.field) ||
        item.field.readOnly || !enabled(item.field)) continue;
    const field = item.field;
    if (field.maxLength >= 0 && draft.answer.length > field.maxLength) continue;
    const prototype = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    const write = Object.getOwnPropertyDescriptor(prototype, 'value')?.set;
    if (!write) continue;
    write.call(field, draft.answer);
    if (field.value !== draft.answer || !field.checkValidity()) {
      write.call(field, '');
      continue;
    }
    field.dispatchEvent(new Event('input', { bubbles: true }));
    filled++;
  }
  return { questions, filled };
}
