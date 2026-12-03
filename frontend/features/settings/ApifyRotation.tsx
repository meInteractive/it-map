import { useState } from 'react';
import { mutate, useApi } from '../../api/client';
import { ActionForm, ErrorText, Field, dateLabel } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';

interface RotationKey {
  slot: number;
  name: string;
  rotationDay: number;
  keyMask: string;
  blockedUntil: number;
  usageStatus?: 'active' | 'uncertain' | 'last';
}

interface RotationView {
  available: boolean;
  revision: number;
  used: number;
  keys: RotationKey[];
  legacy: RotationKey[];
}

const usageLabels = {
  active: 'Сейчас используется',
  uncertain: 'Статус запуска уточняется',
  last: 'Последний использованный ключ',
};

function RotationForm({
  entry,
  slot,
  revision,
  metadataOnly = false,
}: {
  entry?: RotationKey;
  slot: number;
  revision: number;
  metadataOnly?: boolean;
}) {
  const [name, setName] = useState(entry?.name || '');
  const [day, setDay] = useState(String(entry?.rotationDay || ''));
  const [key, setKey] = useState('');
  useDirty(!!key || name !== (entry?.name || '') || day !== String(entry?.rotationDay || ''));

  return (
    <ActionForm
      lockWhileBusy
      onSubmit={async () => {
        await mutate('/api/apify/rotation', 'PUT', {
          slot,
          name,
          rotationDay: Number(day),
          apiKey: key,
          revision,
        });
        setKey('');
      }}
    >
      {(busy) => (
        <>
          <h4>{metadataOnly ? 'Настройки ротации' : (entry?.name ?? 'Добавить ключ Free')}</h4>
          {entry && (!metadataOnly || entry.blockedUntil > Date.now()) && (
            <p>
              {entry.keyMask}
              {entry.blockedUntil > Date.now() &&
                ' · следующая проверка после ' +
                  dateLabel(new Date(entry.blockedUntil).toISOString())}
            </p>
          )}
          {entry?.usageStatus && (
            <p role="status">
              <strong>{usageLabels[entry.usageStatus]}</strong>
            </p>
          )}
          <Field label="Название">
            <input
              className="settings-input"
              value={name}
              onChange={(event) => setName(event.target.value)}
              maxLength={100}
              required
            />
          </Field>
          <Field label="День ротации в месяце">
            <input
              className="settings-input"
              type="number"
              min={1}
              max={31}
              value={day}
              onChange={(event) => setDay(event.target.value)}
              required
            />
          </Field>
          {!metadataOnly && (
            <Field label="Ключ Apify">
              <input
                className="settings-input"
                type="password"
                autoComplete="new-password"
                value={key}
                onChange={(event) => setKey(event.target.value)}
                placeholder={entry ? 'Оставьте пустым, чтобы сохранить ключ' : 'apify_api_…'}
                required={!entry}
              />
            </Field>
          )}
          <button type="submit" className="settings-button" disabled={busy}>
            {entry ? 'Сохранить настройки ключа' : 'Добавить ключ'}
          </button>
        </>
      )}
    </ActionForm>
  );
}

export function ApifyConnectionRotation({ profile }: { profile: 'free' | 'starter' }) {
  const { data, error } = useApi<RotationView>('/api/apify/rotation');
  if (error) return <ErrorText error={error} />;
  if (!data?.available) return null;
  const slot = profile === 'free' ? 0 : 6;
  const entry = data.legacy.find((key) => key.slot === slot);
  if (!entry) return null;
  return (
    <RotationForm
      key={entry.slot + ':' + data.revision}
      entry={entry}
      slot={slot}
      revision={data.revision}
      metadataOnly
    />
  );
}

export default function ApifyRotation() {
  const { data, error } = useApi<RotationView>('/api/apify/rotation', { refreshIntervalMs: 10000 });
  if (error) return <ErrorText error={error} />;
  if (!data?.available) return null;
  const emptySlot = [1, 2, 3, 4, 5].find((slot) => !data.keys.some((key) => key.slot === slot));

  return (
    <article className="settings-card">
      <h3>Ротация ключей Apify Free</h3>
      <p>Настроено ключей Apify {data.used} из 5. В лимит входят Free и Starter выше.</p>
      {data.keys.map((entry) => (
        <RotationForm
          key={entry.slot + ':' + data.revision}
          entry={entry}
          slot={entry.slot}
          revision={data.revision}
        />
      ))}
      {data.used < 5 && emptySlot && (
        <RotationForm key={'new:' + data.revision} slot={emptySlot} revision={data.revision} />
      )}
    </article>
  );
}
