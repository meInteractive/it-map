// Выполняется во вкладке HH и возвращает только структуру видимой части страницы.
export function questionnaireSnapshot() {
  if (location.origin !== 'https://hh.ru' || !document.body) return '';
  const heading = Array.from(document.querySelectorAll('h1,h2,h3,h4,[role="heading"]')).find((item) =>
    item.getClientRects().length > 0 && /^(ответьте на вопросы(?: работодателя)?|вопросы работодателя|анкета соискателя)$/i
      .test(item.textContent?.trim().replace(/\s+/g, ' ') ?? ''));
  const root = heading?.closest('dialog,[role="dialog"],main,[role="main"]')
    ?? (heading ? document.body : document.querySelector('main,[role="main"]') ?? document.body);
  const excluded = 'header,footer,nav,[role="banner"],[role="contentinfo"],[role="navigation"],script,style,link,meta,template,iframe,svg,canvas,img,video,audio,object,embed';
  const tags = new Set(['main', 'section', 'article', 'aside', 'div', 'span', 'p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
    'form', 'dialog', 'fieldset', 'legend', 'label', 'input', 'textarea', 'select', 'option', 'button', 'a', 'ul', 'ol', 'li', 'br']);
  const ids = new Map<string, string>();
  const names = new Map<string, string>();
  const alias = (map: Map<string, string>, value: string, prefix: string) => {
    if (!map.has(value)) map.set(value, prefix + (map.size + 1));
    return map.get(value)!;
  };
  const snapshot = document.implementation.createHTMLDocument('Структура страницы HH');
  let remaining = 5000;
  function copy(element: Element, parent: HTMLElement) {
    if (remaining <= 0 || element.matches(excluded)) return;
    remaining--;
    const tag = element.localName;
    const node = snapshot.createElement(tags.has(tag) ? tag : 'div');
    const id = element.getAttribute('id');
    if (id) node.id = alias(ids, id, 'element-');
    const name = element.getAttribute('name');
    if (name) node.setAttribute('name', name === 'letter' ? 'letter' : alias(names, name, 'field-'));
    for (const attribute of ['for', 'aria-labelledby', 'aria-describedby']) {
      const references = element.getAttribute(attribute)?.trim();
      if (references) node.setAttribute(attribute, references.split(/\s+/).map((value) => alias(ids, value, 'element-')).join(' '));
    }
    const role = element.getAttribute('role');
    if (role && /^(main|form|dialog|heading|group|radiogroup|checkbox|radio|combobox|textbox|button|list|listitem)$/.test(role)) {
      node.setAttribute('role', role);
    }
    const type = element.getAttribute('type');
    if (type && /^(radio|checkbox|text|number|email|tel|hidden|button|submit|reset)$/.test(type)) node.setAttribute('type', type);
    const marker = element.getAttribute('data-qa');
    if (marker && /^(?:vacancy-response|applicant-question|questionnaire)[a-z0-9_ -]{0,90}$/i.test(marker)) node.setAttribute('data-qa', marker);
    for (const attribute of ['required', 'disabled', 'readonly', 'multiple', 'open']) {
      if (element.hasAttribute(attribute)) node.setAttribute(attribute, '');
    }
    if (!element.getClientRects().length) node.setAttribute('data-no-layout', '');
    if (element.hasAttribute('aria-label')) node.setAttribute('data-has-aria-label', '');
    if (element.hasAttribute('placeholder')) node.setAttribute('data-has-placeholder', '');
    parent.append(node);
    for (const child of element.childNodes) {
      if (child instanceof Element) copy(child, node);
      else if (child.nodeType === Node.TEXT_NODE && child.textContent?.trim()) node.append('[текст]');
    }
  }
  copy(root, snapshot.body);
  if (remaining === 0) snapshot.body.append('[снимок ограничен 5000 элементами]');
  return '<!doctype html>\n' + snapshot.documentElement.outerHTML;
}
