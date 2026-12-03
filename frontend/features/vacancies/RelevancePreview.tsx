import { useState } from 'react';
import { request } from '../../api/client';
import type { VacancyRelevancePreview } from '../../../shared/contracts';

const numberFormat = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 1 });
const contributionFormat = new Intl.NumberFormat('ru-RU', {
  maximumFractionDigits: 1,
  signDisplay: 'exceptZero',
});

export default function RelevancePreview({ id }: { id: number }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<VacancyRelevancePreview>();
  async function compare() {
    setBusy(true);
    setError('');
    setResult(undefined);
    try {
      setResult(
        await request<VacancyRelevancePreview>('/api/vacancies/' + id + '/relevance?mode=preview', {
          method: 'POST',
        }),
      );
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : 'Не удалось рассчитать факторы.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="vacancy-info-card vacancy-relevance-preview">
      <h3>Пробная оценка релевантности</h3>
      <p>До 80 баллов за резюме и до 20 за пожелания. Один вызов JEV без сохранения балла.</p>
      <button
        type="button"
        className="vacancy-source-button"
        disabled={busy}
        aria-busy={busy}
        onClick={() => void compare()}
      >
        {busy ? 'Сравниваем…' : 'Сравнить факторы'}
      </button>
      {error && <p role="alert">{error}</p>}
      {result && (
        <div role="status">
          <h4>
            {result.excluded
              ? 'Подтверждённое исключение'
              : `Пробный балл — ${result.score} из 100`}
          </h4>
          <dl>
            <dt>Соответствие резюме (до 80)</dt>
            <dd>{numberFormat.format(result.base)}</dd>
            {(
              [
                ['Пожелания (до +20)', result.preference],
                ['Мягкие исключения', result.soft],
                ['Подтверждённый пробел в навыке', result.skillPenalty],
              ] as const
            ).map(([name, value]) => (
              <div key={name}>
                <dt>{name}</dt>
                <dd>{contributionFormat.format(value)}</dd>
              </div>
            ))}
            {result.adjustment != null && (
              <div>
                <dt>Итоговая поправка с учётом ограничений</dt>
                <dd>{contributionFormat.format(result.adjustment)}</dd>
              </div>
            )}
          </dl>
          <p>
            Сходство с историей, без влияния на балл: отклики —{' '}
            {numberFormat.format(result.appliedSimilarity * 100)}%, скрытия —{' '}
            {numberFormat.format(result.hiddenSimilarity * 100)}%.
          </p>
        </div>
      )}
    </section>
  );
}
