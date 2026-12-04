import { useState } from 'react';
import { load, mutate, useApi } from '../../api/client';
import {
  defaultVacancyDirection,
  vacancyDirectionPath,
  vacancyDirections,
  type VacancyDirection,
} from '../vacancies/direction';

export function VacancyDirectionSetting() {
  const query = useApi<{ direction: VacancyDirection }>(vacancyDirectionPath);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  async function change(direction: VacancyDirection) {
    setSaving(true);
    setError('');
    try {
      await mutate(vacancyDirectionPath, 'PUT', { direction });
      await load(vacancyDirectionPath);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : 'Не удалось сохранить направление.');
    } finally {
      setSaving(false);
    }
  }

  return (
    <section className="account-settings-section" aria-label="Вакансии">
      <label className="account-settings-field">
        <span>Направление вакансий</span>
        <select
          className="settings-input"
          value={query.data?.direction ?? defaultVacancyDirection}
          disabled={!query.data || saving}
          onChange={(event) => void change(event.target.value as VacancyDirection)}
        >
          {vacancyDirections.map(([id, name]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
      </label>
      {(error || query.error) && <p role="alert">{error || query.error?.message}</p>}
    </section>
  );
}
