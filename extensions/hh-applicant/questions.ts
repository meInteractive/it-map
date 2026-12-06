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
  const forms = Array.from(document.querySelectorAll('form,[role="dialog"],dialog[open]'))
    .filter((form) => visible(form) && Array.from(form.querySelectorAll('h1,h2,h3,[role="heading"]')).some(
      (heading) => visible(heading) && /^(вопросы работодателя|вопросы от работодателя|анкета соискателя|ответьте на вопросы работодателя)$/i.test(normalize(heading.textContent ?? '')),
    ));
  // A dialog often wraps one form. Keep the innermost eligible container.
  const scopes = forms.filter((form) => !forms.some((other) => other !== form && form.contains(other)));
  if (scopes.length !== 1) return { questions: [], filled: 0 };

  const fields = Array.from(scopes[0].querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
    'textarea,input:not([type]),input[type="text"],input[type="number"],input[type="email"],input[type="tel"]',
  )).filter((field) => visible(field) && !field.readOnly && !field.matches(':disabled,[aria-disabled="true"]'))
    .map((field) => {
      const named = field.getAttribute('aria-labelledby')?.split(/\s+/)
        .map((key) => document.getElementById(key)?.textContent ?? '').join(' ');
      const labels = Array.from(field.labels ?? []).map((label) => label.textContent ?? '').join(' ');
      return { field, question: normalize(named || labels || field.getAttribute('aria-label') || '') };
    }).filter(({ question }) => question && question.length <= 1200);

  const questions = fields.map(({ question }) => question);
  if (questions.length > 20 || new Set(questions).size !== questions.length) return { questions: [], filled: 0 };
  if (!expected || !drafts || expected.length !== questions.length ||
      expected.some((question, index) => questions[index] !== question)) return { questions, filled: 0 };

  let filled = 0;
  for (const draft of drafts) {
    const item = fields[draft.index];
    if (!item || draft.needsReview || !draft.answer || item.field.value || !item.field.isConnected ||
        !visible(item.field) || item.field.readOnly || item.field.matches(':disabled,[aria-disabled="true"]')) continue;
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
