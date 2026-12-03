import { useEffect, useRef } from 'react';
import {
  BlockTypeSelect,
  BoldItalicUnderlineToggles,
  CodeToggle,
  CreateLink,
  DiffSourceToggleWrapper,
  HighlightToggle,
  InsertTable,
  InsertThematicBreak,
  ListsToggle,
  MDXEditor,
  Separator,
  StrikeThroughSupSubToggles,
  UndoRedo,
  codeBlockPlugin,
  codeMirrorPlugin,
  diffSourcePlugin,
  headingsPlugin,
  linkDialogPlugin,
  linkPlugin,
  listsPlugin,
  markdownShortcutPlugin,
  quotePlugin,
  tablePlugin,
  thematicBreakPlugin,
  toolbarPlugin,
  type MDXEditorMethods,
  type Translation,
} from '@mdxeditor/editor';
import '@mdxeditor/editor/style.css';
import type { MarkdownEditorProps } from './Markdown';
import { safeUrl } from './Common';

const labels: Record<string, string> = {
  'toolbar.toggleGroup': 'Переключатели формата',
  'toolbar.undo': 'Отменить',
  'toolbar.redo': 'Повторить',
  'toolbar.bold': 'Полужирный',
  'toolbar.removeBold': 'Убрать полужирный',
  'toolbar.italic': 'Курсив',
  'toolbar.removeItalic': 'Убрать курсив',
  'toolbar.underline': 'Подчёркивание',
  'toolbar.removeUnderline': 'Убрать подчёркивание',
  'toolbar.inlineCode': 'Встроенный код',
  'toolbar.removeInlineCode': 'Убрать встроенный код',
  'toolbar.highlight': 'Выделить маркером',
  'toolbar.removeHighlight': 'Убрать выделение маркером',
  'toolbar.strikethrough': 'Зачёркивание',
  'toolbar.removeStrikethrough': 'Убрать зачёркивание',
  'toolbar.bulletedList': 'Маркированный список',
  'toolbar.numberedList': 'Нумерованный список',
  'toolbar.checkList': 'Список задач',
  'toolbar.blockTypes.paragraph': 'Абзац',
  'toolbar.blockTypes.quote': 'Цитата',
  'toolbar.blockTypes.heading': 'Заголовок {{level}}',
  'toolbar.blockTypeSelect.selectBlockTypeTooltip': 'Тип блока',
  'toolbar.blockTypeSelect.placeholder': 'Тип блока',
  'toolbar.link': 'Вставить ссылку',
  'toolbar.table': 'Вставить таблицу',
  'toolbar.thematicBreak': 'Горизонтальная линия',
  'toolbar.richText': 'Визуальный редактор',
  'toolbar.source': 'Исходный Markdown',
  'createLink.urlPlaceholder': 'Введите или вставьте адрес ссылки',
  'createLink.saveTooltip': 'Сохранить ссылку',
  'createLink.cancelTooltip': 'Отменить изменение ссылки',
  'dialogControls.save': 'Сохранить',
  'dialogControls.cancel': 'Отмена',
};

function Toolbar() {
  return (
    <DiffSourceToggleWrapper options={['rich-text', 'source']}>
      <UndoRedo />
      <Separator />
      <BoldItalicUnderlineToggles />
      <CodeToggle />
      <HighlightToggle />
      <StrikeThroughSupSubToggles options={['Strikethrough']} />
      <Separator />
      <ListsToggle />
      <BlockTypeSelect />
      <CreateLink />
      <InsertTable />
      <InsertThematicBreak />
    </DiffSourceToggleWrapper>
  );
}

const plugins = [
  headingsPlugin(),
  quotePlugin(),
  listsPlugin(),
  linkPlugin({ validateUrl: (url) => Boolean(safeUrl(url)), disableAutoLink: true }),
  linkDialogPlugin(),
  tablePlugin(),
  thematicBreakPlugin(),
  codeBlockPlugin(),
  codeMirrorPlugin({ codeBlockLanguages: {}, autoLoadLanguageSupport: false }),
  markdownShortcutPlugin(),
  diffSourcePlugin(),
  toolbarPlugin({ toolbarContents: Toolbar }),
];

export default function VisualMarkdownEditor({
  value,
  onChange,
  limit = 1000,
  label = 'Комментарий',
  className = '',
  footer,
  placeholder,
}: MarkdownEditorProps) {
  const editor = useRef<MDXEditorMethods>(null);
  const externalValue = useRef(value);
  const count = Array.from(value).length;
  const isResume = className.includes('resume');
  const translation: Translation = (key, fallback, interpolations) =>
    Object.entries(interpolations ?? {}).reduce(
      (text, [name, replacement]) => text.replaceAll(`{{${name}}}`, String(replacement)),
      key === 'contentArea.editableMarkdown' ? label : (labels[key] ?? fallback),
    );

  useEffect(() => {
    if (externalValue.current !== value) {
      externalValue.current = value;
      editor.current?.setMarkdown(value);
    }
  }, [value]);

  return (
    <div
      className={'markdown-editor mdx-markdown-editor' + (isResume ? '' : ' crm-editor')}
      role="group"
      aria-label={'Редактор: ' + label}
      aria-invalid={count > limit}
    >
      <MDXEditor
        ref={editor}
        className="app-mdx-editor"
        markdown={value}
        contentEditableClassName={'markdown-content ' + className}
        plugins={plugins}
        suppressHtmlProcessing
        trim={false}
        placeholder={placeholder}
        translation={translation}
        onChange={(next, initial) => {
          if (initial || next === externalValue.current) return;
          externalValue.current = next;
          onChange(next);
        }}
      />
      <div className={isResume ? 'resume-footer' : 'crm-editor-foot'}>
        <span className={'count' + (count > limit ? ' error' : '')}>
          {count.toLocaleString('ru-RU')} / {limit.toLocaleString('ru-RU')}
          {isResume && ' символов'}
        </span>
        {footer}
      </div>
    </div>
  );
}
