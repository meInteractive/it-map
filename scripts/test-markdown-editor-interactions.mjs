import assert from 'node:assert/strict';
import { createElement as h, useState } from 'react';
import { act, create } from 'react-test-renderer';
import { moduleFor } from './test-support.mjs';

const { MarkdownEditor } = await moduleFor('frontend/components/Markdown.tsx');
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
const changes = [];
let root;
function ControlledEditor() {
  const [value, setValue] = useState('😀');
  return h(MarkdownEditor, {
    value, limit: 2, label: 'Синтетическая заметка',
    onChange(next) { changes.push(next); setValue(next); },
  });
}
const textarea = () => root.root.findByType('textarea');
const editor = () => root.root.findByProps({ 'aria-label': 'Редактор: Синтетическая заметка' });
const count = () => root.root.findAll(n => typeof n.props.className === 'string' &&
  n.props.className.split(' ').includes('count'))[0];
const change = async value => act(async () => {
  textarea().props.onChange({ target: { value } });
});

try {
  await act(async () => { root = create(h(ControlledEditor)); });

  // 16, 19. onChange реально обновляет controlled value; emoji — один символ.
  assert.equal(textarea().props.value, '😀');
  assert.match(count().children.join(''), /1 \/ 2/);
  await change('😀x');
  assert.equal(changes.at(-1), '😀x');
  assert.equal(textarea().props.value, '😀x');
  assert.match(count().children.join(''), /2 \/ 2/);

  // 20. На границе валидно, после превышения инвалидно.
  assert.equal(editor().props['aria-invalid'], false);
  await change('😀xy');
  assert.equal(editor().props['aria-invalid'], true);
  assert.ok(count().props.className.includes('error'));
  assert.match(count().children.join(''), /3 \/ 2/);
  await change('😀x');
  assert.equal(editor().props['aria-invalid'], false);

  // Переключение визуального режима и исходника проверяется браузерным сценарием GO-480.
  console.log('PASS: MarkdownEditor, управляемое значение, emoji и лимит');
} finally {
  if (root) await act(async () => root.unmount());
}
