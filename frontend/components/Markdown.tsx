import { lazy, Suspense, type ReactNode } from 'react';
import { safeUrl } from './Common';

function inline(value: string): ReactNode[] {
  return value
    .split(
      /(`[^`\n]+`|<u>[^\n]*?<\/u>|==[^=\n]+==|~~[^~\n]+~~|\*\*[^*\n]+\*\*|\*[^*\n]+\*|\[[^\]]+\]\([^\s)]+\))/g,
    )
    .map((part, i) => {
      if (/^`[^`]+`$/.test(part)) return <code key={i}>{part.slice(1, -1)}</code>;
      if (/^<u>.*<\/u>$/.test(part)) return <u key={i}>{inline(part.slice(3, -4))}</u>;
      if (/^==[^=]+==$/.test(part)) return <mark key={i}>{inline(part.slice(2, -2))}</mark>;
      if (/^~~[^~]+~~$/.test(part)) return <del key={i}>{inline(part.slice(2, -2))}</del>;
      if (/^\*\*[^*]+\*\*$/.test(part)) return <strong key={i}>{part.slice(2, -2)}</strong>;
      if (/^\*[^*]+\*$/.test(part)) return <em key={i}>{part.slice(1, -1)}</em>;
      const link = part.match(/^\[([^\]]+)\]\(([^)]+)\)$/);
      if (link && (safeUrl(link[2]) || /^[A-Z_]+\.md(?:#[\w-]+)?$/.test(link[2])))
        return (
          <a key={i} href={safeUrl(link[2]) || link[2]} target="_blank" rel="noopener noreferrer">
            {link[1]}
          </a>
        );
      return part;
    });
}
export function Markdown({
  value,
  empty = 'Комментарий пока пустой.',
  className = 'rendered-md',
}: {
  value: string;
  empty?: string;
  className?: string;
}) {
  const lines = String(value || '')
      .replace(/\r/g, '')
      .split('\n'),
    nodes: ReactNode[] = [];
  const cells = (l: string) =>
    l
      .trim()
      .replace(/^\||\|$/g, '')
      .split(/(?<!\\)\|/)
      .map((c) => c.trim().replace(/\\\|/g, '|'));
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (/^<!--/.test(line)) continue;
    if (line.startsWith('```')) {
      const code = [];
      while (++i < lines.length && !lines[i].startsWith('```')) code.push(lines[i]);
      nodes.push(
        <pre key={i}>
          <code>{code.join('\n')}</code>
        </pre>,
      );
      continue;
    }
    if (line.includes('|') && /^\s*\|?\s*:?-{3,}/.test(lines[i + 1] || '')) {
      const header = cells(line),
        rows: string[][] = [];
      i++;
      while (i + 1 < lines.length && lines[i + 1].includes('|') && lines[i + 1].trim())
        rows.push(cells(lines[++i]));
      nodes.push(
        <div className="docs-table-wrap" key={i}>
          <table>
            <thead>
              <tr>
                {header.map((c, j) => (
                  <th key={j}>{inline(c)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((r, j) => (
                <tr key={j}>
                  {r.map((c, k) => (
                    <td key={k}>{inline(c)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>,
      );
      continue;
    }
    if (/^\s*(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$/.test(line)) {
      nodes.push(<hr key={i} />);
      continue;
    }
    const h = line.match(/^(#{1,6})\s+(.+)/);
    if (h) {
      const Tag = ('h' + h[1].length) as 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6';
      nodes.push(<Tag key={i}>{inline(h[2])}</Tag>);
      continue;
    }
    const list = line.match(/^\s*([-*]|\d+\.)\s+(.+)/);
    if (list) {
      const ordered = /\d/.test(list[1]),
        items = [list[2]];
      while (i + 1 < lines.length && /^\s*([-*]|\d+\.)\s+/.test(lines[i + 1]))
        items.push(lines[++i].replace(/^\s*([-*]|\d+\.)\s+/, ''));
      const Tag = ordered ? 'ol' : 'ul';
      nodes.push(
        <Tag key={i}>
          {items.map((v, j) => (
            <li key={j}>
              {/^\[([ xX])\]\s+/.test(v) ? (
                <>
                  <input type="checkbox" checked={v[1].toLowerCase() === 'x'} readOnly disabled />{' '}
                  {inline(v.replace(/^\[([ xX])\]\s+/, ''))}
                </>
              ) : (
                inline(v)
              )}
            </li>
          ))}
        </Tag>,
      );
      continue;
    }
    if (/^>\s?/.test(line))
      nodes.push(<blockquote key={i}>{inline(line.replace(/^>\s?/, ''))}</blockquote>);
    else if (line.trim()) nodes.push(<p key={i}>{inline(line)}</p>);
  }
  return (
    <div className={className}>
      {nodes.length ? nodes : <div className="history-empty">{empty}</div>}
    </div>
  );
}
const VisualMarkdownEditor = lazy(() => import('./VisualMarkdownEditor'));

export interface MarkdownEditorProps {
  value: string;
  onChange: (value: string) => void;
  limit?: number;
  label?: string;
  className?: string;
  footer?: ReactNode;
  placeholder?: string;
}

export function MarkdownEditor({
  value,
  onChange,
  limit = 1000,
  label = 'Комментарий',
  className = '',
  footer,
  placeholder,
}: MarkdownEditorProps) {
  const count = Array.from(value).length;
  const isResume = className.includes('resume');
  return (
    <div
      className={'markdown-editor mdx-markdown-editor' + (isResume ? '' : ' crm-editor')}
      role="group"
      aria-label={'Редактор: ' + label}
      aria-invalid={count > limit}
    >
      <Suspense fallback={<p role="status">Загрузка редактора…</p>}>
        <VisualMarkdownEditor
          value={value}
          onChange={onChange}
          label={label}
          className={className}
          placeholder={placeholder}
        />
      </Suspense>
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
