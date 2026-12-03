import { useState } from 'react';
import { mutate, request, useApi } from '../../api/client';
import { ActionForm, State } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';
import type { RelevanceRules as Rules } from '../../../shared/contracts';

const fields = [
  { key: 'resumeWeight', label: 'Доля резюме', max: 100 },
  { key: 'softPenalty', label: 'Максимальный штраф за мягкое исключение', max: 20 },
  { key: 'skillPenalty', label: 'Штраф за подтверждённый пробел в навыке', max: 20 },
] as const;

function RulesForm({ initial }: { initial: Rules }) {
  const [saved, setSaved] = useState(initial);
  const [draft, setDraft] = useState({
    resumeWeight: String(initial.resumeWeight),
    softPenalty: String(initial.softPenalty),
    skillPenalty: String(initial.skillPenalty),
  });
  const [message, setMessage] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [refreshError, setRefreshError] = useState('');
  const dirty = fields.some(({ key }) => draft[key] !== String(saved[key]));
  const valid = fields.every(
    ({ key, max }) => /^\d+$/.test(draft[key]) && Number(draft[key]) <= max,
  );
  function apply(result: Rules) {
    setSaved(result);
    setDraft({
      resumeWeight: String(result.resumeWeight),
      softPenalty: String(result.softPenalty),
      skillPenalty: String(result.skillPenalty),
    });
  }
  async function refresh() {
    if (dirty && !window.confirm('Сбросить несохранённые изменения формулы?')) return;
    setRefreshing(true);
    setRefreshError('');
    try {
      apply(await request<Rules>('/api/profile/prompts/relevance-weights'));
      setMessage('Формула обновлена.');
    } catch (error) {
      setRefreshError(error instanceof Error ? error.message : 'Не удалось обновить формулу.');
    } finally {
      setRefreshing(false);
    }
  }
  useDirty(dirty);

  return (
    <ActionForm
      className="resume-form"
      disabled={refreshing}
      onSubmit={async () => {
        if (!valid) return;
        const result = await mutate<Rules>('/api/profile/prompts/relevance-weights', 'PUT', {
          resumeWeight: Number(draft.resumeWeight),
          softPenalty: Number(draft.softPenalty),
          skillPenalty: Number(draft.skillPenalty),
          revision: saved.revision,
        });
        apply(result);
        setRefreshError('');
        setMessage('Формула сохранена.');
      }}
    >
      {(busy) => (
        <>
          {fields.map(({ key, label, max }) => (
            <label key={key} className="crm-field">
              {label}
              <input
                type="number"
                min={0}
                max={max}
                step={1}
                required
                disabled={busy || refreshing}
                value={draft[key]}
                onChange={(event) => {
                  setDraft({ ...draft, [key]: event.target.value });
                  setMessage('');
                }}
              />
            </label>
          ))}
          <p>
            Доля пожеланий —{' '}
            {/^\d+$/.test(draft.resumeWeight) && Number(draft.resumeWeight) <= 100
              ? 100 - Number(draft.resumeWeight)
              : '—'}{' '}
            из 100. Суммарное снижение ограничено 20 баллами.
          </p>
          <button
            type="submit"
            className="settings-button"
            disabled={busy || refreshing || !dirty || !valid}
          >
            Сохранить формулу
          </button>
          <button
            type="button"
            className="settings-button secondary"
            disabled={busy || refreshing}
            onClick={() => void refresh()}
          >
            Обновить формулу
          </button>
          {refreshError && <p role="alert">{refreshError}</p>}
          {message && <p role="status">{message}</p>}
        </>
      )}
    </ActionForm>
  );
}

export default function RelevanceRules() {
  const q = useApi<Rules>('/api/profile/prompts/relevance-weights');
  return (
    <div>
      <h3>Формула пробной релевантности</h3>
      <State loading={!q.data && q.loading} error={q.error}>
        {q.data && <RulesForm initial={q.data} />}
      </State>
    </div>
  );
}
