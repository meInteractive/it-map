export type LetterFillResult = 'filled' | 'wrong_page' | 'blocked' | 'field_unavailable' | 'waiting' | 'expanded' | 'field_occupied' | 'empty';

// Исполняется в изолированном контексте вкладки HH.
export function fillLetter(id: string, text: string, expand = false): LetterFillResult {
  if (
    location.origin !== 'https://hh.ru' ||
    (location.pathname !== '/vacancy/' + id && location.pathname !== '/vacancy/' + id + '/')
  ) return 'wrong_page';
  if (!text.trim()) return 'empty';

  const visible = (element: Element) => element.getClientRects().length > 0;
  const blockers = document.querySelectorAll(
    '[data-qa*="captcha"], input[name="captcha"], input[autocomplete="one-time-code"], input[autocomplete="current-password"]',
  );
  if (Array.from(blockers).some(visible)) return 'blocked';

  const fields = Array.from(document.querySelectorAll<HTMLTextAreaElement>(
    'textarea[data-qa="vacancy-response-popup-form-letter-input"], ' +
    '[data-qa="vacancy-response-popup-form"] textarea[name="letter"], ' +
    'form textarea[name="letter"], form textarea[aria-label="Сопроводительное письмо" i]',
  )).filter((field) => visible(field) && !field.matches(':disabled,[aria-disabled="true"]') && !field.readOnly);
  if (fields.length === 0 && expand) {
    const controls = Array.from(document.querySelectorAll<HTMLButtonElement>(
      '[data-qa="vacancy-response-popup-form"] button[type="button"], ' +
      '[data-qa="vacancy-response-popup"] button[type="button"], ' +
      '[role="dialog"] button[type="button"], dialog[open] button[type="button"]',
    )).filter((button) => visible(button) && !button.matches(':disabled,[aria-disabled="true"]') &&
      button.textContent?.trim().replace(/\s+/g, ' ') === 'Добавить сопроводительное письмо');
    if (controls.length !== 1) return 'waiting';
    controls[0].click();
    return 'expanded';
  }
  if (fields.length !== 1) return fields.length === 0 ? 'waiting' : 'field_unavailable';
  const [field] = fields;
  if (field.value !== '') return 'field_occupied';
  if (field.maxLength >= 0 && text.length > field.maxLength) return 'field_unavailable';

  // Событие input даёт форме HH возможность обновить собственное состояние.
  const value = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value');
  if (!value?.set) return 'field_unavailable';
  value.set.call(field, text);
  field.dispatchEvent(new Event('input', { bubbles: true }));
  return field.value === text ? 'filled' : 'field_unavailable';
}
