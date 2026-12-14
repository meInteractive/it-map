import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { useApi } from '../../api/client';

export interface NamedResume {
  emoji?: string;
  id: number;
  name: string;
  markdown: string;
}

export interface Resumes {
  emojiOptions?: string[];
  primary: number;
  revision: number;
  legacyRevision: number;
  items: NamedResume[];
}

type Choice = { id?: number; all?: boolean };
const BrowserResume = createContext<{ choice: Choice; choose: (id: number) => void } | null>(null);

// В браузере хранится только номер резюме для текущего пользователя.
export function BrowserResumeProvider({ user, children }: { user: string; children: ReactNode }) {
  const key = 'itmap:resume:v1:' + encodeURIComponent(user);
  function read(): Choice {
    try {
      const value = Number(localStorage.getItem(key));
      return [1, 2, 3].includes(value) ? { id: value } : {};
    } catch {
      return {};
    }
  }
  const [choice, setChoice] = useState(read);
  useEffect(() => {
    const sync = (event: StorageEvent) => {
      if (event.key === key || event.key === null) setChoice(read());
    };
    window.addEventListener('storage', sync);
    return () => window.removeEventListener('storage', sync);
  }, [key]);
  function choose(id: number) {
    if (!id) {
      setChoice({ ...choice, all: true });
      return;
    }
    setChoice({ id });
    try {
      localStorage.setItem(key, String(id));
    } catch {
      /* Без хранилища выбор действует до перезагрузки. */
    }
  }
  return <BrowserResume.Provider value={{ choice, choose }}>{children}</BrowserResume.Provider>;
}

export function useBrowserResume(data?: Resumes) {
  const scope = useContext(BrowserResume);
  const selected = scope?.choice.id;
  const valid = data?.items?.some((item) => item.id === selected);
  const id = !data || valid ? selected : data.primary;
  return { id, filter: valid && !scope?.choice.all ? id : undefined, choose: scope?.choose };
}

export function useResumeSelection(enabled = true, mode: 'active' | 'filter' | 'draft' = 'active') {
  const { data, error } = useApi<Resumes>(enabled ? '/api/profile/resumes?view=options' : null);
  const browser = useBrowserResume(data);
  const [draft, setDraft] = useState<number>();
  const items = data?.items ?? [];
  const local = mode === 'draft' || !browser.choose;
  const id = local && items.some((item) => item.id === draft) ? draft : browser.id;
  const filter = mode === 'filter';
  return {
    id,
    filter: browser.filter,
    items,
    multiple: items.length > 1,
    control: items.length ? (
      <label className={filter ? 'application-status-filter' : 'crm-field'}>
        <span>Резюме</span>
        <select
          aria-label="Резюме"
          style={{ maxWidth: 'min(220px, 70vw)' }}
          value={filter ? (browser.filter ?? '') : id}
          onChange={(event) => {
            const next = Number(event.target.value);
            if (local) setDraft(next);
            else browser.choose?.(next);
          }}
        >
          {filter && <option value="">Все резюме</option>}
          {items.map((item) => (
            <option key={item.id} value={item.id}>
              {item.emoji ? item.emoji + ' ' + item.name : item.name}
            </option>
          ))}
        </select>
      </label>
    ) : error ? (
      <div className="error" role="alert">
        Не удалось загрузить список резюме.
      </div>
    ) : null,
  };
}
