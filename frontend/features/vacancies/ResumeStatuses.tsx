import type { Vacancy } from '../../../shared/contracts';

export function ResumeStatuses({ v }: { v: Vacancy }) {
  if (!v.resumeStatuses?.length)
    return (
      <span className={'vacancy-status-badge' + (v.applicationId ? ' active' : '')}>
        {v.applicationStatus || (v.applicationId ? 'Без статуса' : 'Нет отклика')}
      </span>
    );
  return (
    <span className="vacancy-status-stack">
      {v.resumeStatuses.map((item) => {
        const status = item.status || 'Без статуса';
        return (
          <span
            key={item.id}
            className="vacancy-status-badge active resume-status-badge"
            data-rejected={item.status === 'Отказ'}
            title={item.name}
            aria-label={item.name + ' — ' + status}
          >
            <span aria-hidden="true">{item.emoji}</span>
            {status}
          </span>
        );
      })}
    </span>
  );
}
