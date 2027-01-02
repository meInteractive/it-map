import { useState } from 'react';
import { mutate, request, useApi } from '../../api/client';
import { ActionForm, State } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';
import type { RelevanceRules as Rules } from '../../../shared/contracts';

const fields = [
  { key: 'resumeWeight', label: 'Баллы за соответствие резюме', max: 100 },
  { key: 'preferenceWeight', label: 'Баллы за совпадение с пожеланиями', max: 100 },
  { key: 'softPenalty', label: 'Максимальный штраф за мягкое исключение', max: 20 },
  { key: 'hardPenalty', label: 'Штраф за нарушение явного запрета', max: 20 },
  { key: 'skillPenalty', label: 'Штраф за подтверждённый пробел в навыке', max: 20 },
] as const;

function toDraft(rules: Rules) {
  return {
    resumeWeight: String(rules.resumeWeight),
    preferenceWeight: String(100 - rules.resumeWeight),
    softPenalty: String(rules.softPenalty),
    hardPenalty: String(rules.hardPenalty),
    skillPenalty: String(rules.skillPenalty),
  };
}

function RulesForm({ initial }: { initial: Rules }) {
  const [saved, setSaved] = useState(initial);
  const [draft, setDraft] = useState(toDraft(initial));
  const [message, setMessage] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [refreshError, setRefreshError] = useState('');
  const savedDraft = toDraft(saved);
  const dirty = fields.some(({ key }) => draft[key] !== savedDraft[key]);
  const valid =
    fields.every(({ key, max }) => /^\d+$/.test(draft[key]) && Number(draft[key]) <= max) &&
    Number(draft.resumeWeight) + Number(draft.preferenceWeight) === 100;
  function apply(result: Rules) {
    setSaved(result);
    setDraft(toDraft(result));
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
          hardPenalty: Number(draft.hardPenalty),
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
                  const value = event.target.value;
                  const next = { ...draft, [key]: value };
                  if (/^\d+$/.test(value) && Number(value) <= 100) {
                    if (key === 'resumeWeight') next.preferenceWeight = String(100 - Number(value));
                    if (key === 'preferenceWeight') next.resumeWeight = String(100 - Number(value));
                  }
                  setDraft(next);
                  setMessage('');
                }}
              />
            </label>
          ))}
          <p>Баллы за резюме и пожелания в сумме дают 100. Максимальное снижение — 20 баллов.</p>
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
