import type { VacancyDetail } from '../../../shared/contracts';
import { safeUrl } from '../../components/Common';

export interface VacancySourceLink {
  key: string;
  href: string;
  label: string;
  infoLabel: string;
}

// Источники вакансий должны вести только на проверенные внешние HTTP(S) адреса.
export function httpVacancySource(value: unknown): string | undefined {
  const url = safeUrl(value);
  if (!url) return undefined;
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'https:' || parsed.protocol === 'http:' ? url : undefined;
  } catch {
    return undefined;
  }
}

export function canonicalHHVacancyLink(value: string) {
  const href = httpVacancySource(value);
  if (!href) return undefined;
  const url = new URL(href);
  if (
    url.protocol !== 'https:' ||
    url.username ||
    url.password ||
    url.port ||
    (url.hostname !== 'hh.ru' && !url.hostname.endsWith('.hh.ru'))
  )
    return undefined;
  const match = /^\/vacancy\/([1-9][0-9]{0,11})\/?$/.exec(url.pathname);
  return match && match[0] === url.pathname ? 'https://hh.ru/vacancy/' + match[1] : undefined;
}

export function vacancySourceLabel(href: string): string {
  const host = new URL(href).hostname.replace(/^www\./, '').replace(/\.$/, '');
  const on = (domain: string) => host === domain || host.endsWith('.' + domain);
  if (on('hh.ru')) return 'HH';
  if (on('getmatch.ru')) return 'Getmatch';
  if (on('t.me') || on('telegram.me')) return 'Telegram';
  return host;
}

export function vacancySourceLinks(v: VacancyDetail): VacancySourceLink[] {
  const links: VacancySourceLink[] = [];
  const seen = new Set<string>();
  function add(value: unknown, label: string, infoLabel?: string) {
    const href = httpVacancySource(value);
    if (!href) return;
    const hh = canonicalHHVacancyLink(href);
    const key = hh ?? new URL(href).href;
    if (seen.has(key)) return;
    seen.add(key);
    links.push({
      key,
      href: hh ?? href,
      label: hh ? 'Открыть на HH' : label,
      infoLabel: infoLabel ?? vacancySourceLabel(href),
    });
  }

  add(v.url, 'Открыть источник');
  for (const source of v.publicationSources || [])
    add(source.url, 'Дополнительный источник #' + source.candidateId);
  for (const source of v.telegramSources || [])
    add(source.messageUrl, 'Пост в ' + source.channelName, 'Пост в ' + source.channelName);
  return links;
}
