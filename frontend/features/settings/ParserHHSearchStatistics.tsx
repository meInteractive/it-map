import { useState } from 'react';
import { useApi } from '../../api/client';
import { State } from '../../components/Common';

interface SearchMethodStats {
  runs: number;
  found: number;
  published: number;
}

interface SearchStatistics {
  roles: SearchMethodStats;
  keywords: SearchMethodStats;
  unknown: SearchMethodStats;
  overlap: number;
}

function isCount(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
}

function isMethodStats(value: unknown): value is SearchMethodStats {
  if (!value || typeof value !== 'object') return false;
  const stats = value as Partial<SearchMethodStats>;
  return isCount(stats.runs) && isCount(stats.found) && isCount(stats.published);
}

export default function ParserHHSearchStatistics() {
  const [days, setDays] = useState('7');
  const q = useApi<SearchStatistics>('/api/scheduler/hh-search-statistics?days=' + days, {
    refreshIntervalMs: 60000,
  });
  const data = q.data;
  const stats =
    data &&
    isMethodStats(data.roles) &&
    isMethodStats(data.keywords) &&
    isMethodStats(data.unknown) &&
    isCount(data.overlap)
      ? data
      : undefined;
  const error =
    q.error ?? (data && !stats ? new Error('Некорректный ответ статистики поиска HH.') : undefined);
  return (
    <section>
      <h3>Результаты поиска HH</h3>
      <label>
        Период{' '}
        <select value={days} onChange={(event) => setDays(event.target.value)}>
          <option value="1">Последние 24 часа</option>
          <option value="7">Последние 7 дней</option>
          <option value="30">Последние 30 дней</option>
        </select>
      </label>
      <State loading={q.loading && !stats} error={error}>
        {stats && (
          <>
            <table>
              <thead>
                <tr>
                  <th scope="col">Способ поиска</th>
                  <th scope="col">Запуски</th>
                  <th scope="col">Найдено уникальных</th>
                  <th scope="col">Впервые опубликовано</th>
                </tr>
              </thead>
              <tbody>
                {(
                  [
                    ['По ролям HH', stats.roles],
                    ['По ключевым фразам', stats.keywords],
                    ['Способ неизвестен', stats.unknown],
                  ] as const
                ).map(([name, method]) => (
                  <tr key={name}>
                    <th scope="row">{name}</th>
                    <td>{method.runs}</td>
                    <td>{method.found}</td>
                    <td>{method.published}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p>
              Найдено обоими способами за период <strong>{stats.overlap}</strong>
            </p>
            <p className="resume-hint">
              Публикация засчитывается способу, которым вакансию нашли впервые. Для старых записей
              способ и число находок могут быть неизвестны.
            </p>
          </>
        )}
      </State>
    </section>
  );
}
