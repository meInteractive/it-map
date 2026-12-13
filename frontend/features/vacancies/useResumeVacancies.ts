import { useMemo } from 'react';
import type { ApplicationsResponse, Vacancy } from '../../../shared/contracts';
import { useApi } from '../../api/client';
import { useResumeSelection } from '../settings/ResumeSelect';

// В старой проекции вакансии виден только последний отклик.
// Для нескольких резюме используем общий кэш личных откликов.
export function useResumeVacancies() {
  const resume = useResumeSelection();
  const q = useApi<ApplicationsResponse>(resume.multiple ? '/api/crm/applications' : null);
  const byVacancy = useMemo(() => {
    const result = new Map<number, ApplicationsResponse['records'][number]>();
    for (const record of q.data?.records ?? []) {
      if (
        record.vacancyId &&
        (record.resume?.id ?? 1) === resume.id &&
        !result.has(record.vacancyId)
      )
        result.set(record.vacancyId, record);
    }
    return result;
  }, [q.data, resume.id]);
  function project<T extends Vacancy>(v: T): T {
    if (!resume.multiple || !q.data?.records) return v;
    const record = byVacancy.get(v.id);
    return { ...v, applicationId: record?.id ?? null, applicationStatus: record?.status ?? '' };
  }
  return { ...resume, project };
}
