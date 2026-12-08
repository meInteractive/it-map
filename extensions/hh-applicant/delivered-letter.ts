const label = (element: Element) => element.textContent?.trim().replace(/\s+/g, ' ');
const visible = (element: Element) => element.getClientRects().length > 0;
const enabled = (element: Element) => visible(element) && !element.matches(':disabled,[aria-disabled="true"]');
const headingSelector = 'h1,h2,h3,h4,[role="heading"]';
const openLabels = new Set([
  'Приложить сопроводительное',
  'Приложить сопроводительное письмо',
  'Добавить сопроводительное письмо',
]);

const deliveryLabel = 'Резюме доставлено';

function deliveryCard() {
  const topic = '[data-qa="vacancy-response-link-view-topic"]';
  for (const element of document.querySelectorAll('div,span')) {
    const hasDeliveryLabel = label(element) === deliveryLabel || Array.from(element.childNodes)
      .some((node) => node.nodeType === Node.TEXT_NODE && node.textContent?.trim().replace(/\s+/g, ' ') === deliveryLabel);
    if (!hasDeliveryLabel || !visible(element)) continue;
    // Текстовый статус HH относится к карточке, в которой есть действие чата.
    for (let card = element.parentElement; card && !card.matches('main,body,[role="main"]'); card = card.parentElement) {
      if (Array.from(card.querySelectorAll(topic)).some(visible)) return card;
    }
  }
}

export function deliveredResume() {
  return Array.from(document.querySelectorAll(headingSelector))
    .some((heading) => visible(heading) && label(heading) === deliveryLabel) || Boolean(deliveryCard());
}

export function letterOpener() {
  const scope = deliveryCard() ?? document;
  const buttons = Array.from(scope.querySelectorAll<HTMLButtonElement>('button'))
    .filter((button) => enabled(button) && openLabels.has(label(button) ?? '') &&
      (button.type === 'button' || !button.form));
  return buttons.length === 1 ? buttons[0] : undefined;
}

export function letterDialog() {
  const dialogs = Array.from(document.querySelectorAll('dialog[open],[role="dialog"],[aria-modal="true"]'))
    .filter((dialog) => visible(dialog) && Array.from(dialog.querySelectorAll(headingSelector))
      .some((heading) => visible(heading) && label(heading) === 'Сопроводительное письмо'));
  if (dialogs.length !== 1) return;
  const [dialog] = dialogs;
  const fields = Array.from(dialog.querySelectorAll('textarea'))
    .filter((field) => enabled(field) && !field.readOnly);
  const buttons = Array.from(dialog.querySelectorAll('button'))
    .filter((button) => visible(button) && label(button) === 'Отправить');
  if (fields.length !== 1 || buttons.length !== 1) return;
  return { field: fields[0], send: buttons[0] };
}

export function applicationLetterDialog() {
  const candidates = Array.from(document.querySelectorAll(
    'dialog[open],[role="dialog"],[aria-modal="true"],[data-qa="vacancy-response-popup"]',
  )).filter((dialog) => visible(dialog) && Array.from(dialog.querySelectorAll(headingSelector + ',div,span'))
    .some((heading) => visible(heading) && label(heading) === 'Отклик на вакансию'));
  const dialogs = candidates.filter((dialog) => !candidates.some((outer) => outer !== dialog && outer.contains(dialog)));
  if (dialogs.length !== 1) return;
  const [dialog] = dialogs;
  if (Array.from(dialog.querySelectorAll(
    '[data-qa~="vacancy-response-question"],select,input:not([type="hidden"]),[contenteditable="true"]',
  )).some(visible)) return;
  const fields = Array.from(dialog.querySelectorAll('textarea')).filter(visible);
  const buttons = Array.from(dialog.querySelectorAll('button'))
    .filter((button) => visible(button) && label(button) === 'Откликнуться');
  if (fields.length !== 1 || buttons.length !== 1) return;

  const [field] = fields;
  const isLetter = field.matches(
    '[data-qa="vacancy-response-popup-form-letter-input"],[name="letter"],' +
    '[placeholder="Сопроводительное письмо" i],[aria-label="Сопроводительное письмо" i]',
  );
  if (!isLetter || !enabled(field) || field.readOnly) return;
  return { field, send: buttons[0] };
}

export function writeLetter(field: HTMLTextAreaElement, text: string) {
  if (field.value || (field.maxLength >= 0 && text.length > field.maxLength)) return false;
  const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set;
  if (!setter) return false;
  setter.call(field, text);
  field.dispatchEvent(new Event('input', { bubbles: true }));
  return field.value === text;
}

export function canSendLetter(button: HTMLButtonElement) {
  return enabled(button);
}

export function letterChallenge() {
  return Array.from(document.querySelectorAll(
    '[data-qa*="captcha"],input[name="captcha"],input[autocomplete="one-time-code"],input[autocomplete="current-password"]',
  )).some(visible);
}
