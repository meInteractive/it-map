import { useMemo } from 'react';
import type { ApplicationsResponse, Vacancy } from '../../../shared/contracts';
import { useApi } from '../../api/client';
import { useResumeSelection } from '../settings/ResumeSelect';

export function useResumeVacancies() {
  const resume = useResumeSelection();
  const q = useApi<ApplicationsResponse>(resume.multiple ? '/api/crm/applications' : null);
  const byVacancy = useMemo(() => {
    const result = new Map<number, ApplicationsResponse['records']>();
    for (const record of q.data?.records ?? []) {
      if (!record.vacancyId) continue;
      const rows = result.get(record.vacancyId) ?? [];
      rows.push(record);
      result.set(record.vacancyId, rows);
    }
    return result;
  }, [q.data]);
  function project<T extends Vacancy>(v: T): T {
    if (!resume.items.length) return v;
    if (!resume.multiple) {
      const item = resume.items[0];
      return {
        ...v,
        resumeStatuses: v.applicationId
          ? [
              {
                id: item.id,
                name: item.name,
                emoji: item.emoji ?? '🔵',
                status: v.applicationStatus,
              },
            ]
          : [],
      };
    }
    if (!q.data?.records) return v;
    const records = byVacancy.get(v.id) ?? [];
    // Только активное резюме определяет доступность нового отклика.
    const active = records.find((r) => (r.resume?.id ?? 1) === resume.id);
    const resumeStatuses = records
      .map((r) => {
        const id = r.resume?.id ?? 1;
        const item = resume.items.find((i) => i.id === id);
        return {
          id,
          emoji: item?.emoji ?? ['🔵', '🟢', '🟣'][id - 1] ?? '📄',
          name: item?.name ?? r.resume?.name ?? 'Резюме №' + id,
          status: r.status,
        };
      })
      .sort((a, b) => a.id - b.id);
    return {
      ...v,
      applicationId: active?.id ?? null,
      applicationStatus: active?.status ?? '',
      resumeStatuses,
    };
  }
  return { ...resume, project };
}
