import { useState, type FormEvent } from 'react';
import { request, useApi, invalidate } from '../api/client';

type Status = { enabled: boolean; phone: string; pendingPhone?: string };
type Action = {
  action: 'start' | 'verify' | 'bind' | 'confirm' | 'unlink';
  identifier?: string;
  phone?: string;
  consent?: boolean;
  password?: string;
  attempt?: string;
  code?: string;
};

function submit<T>(body: Action) {
  return request<T>('/api/session/telegram', { method: 'POST', body: JSON.stringify(body) });
}

export function TelegramLogin() {
  const { data } = useApi<Status>('/api/session/telegram');
  const [active, setActive] = useState(false);
  const [identifier, setIdentifier] = useState('');
  const [attempt, setAttempt] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (!data?.enabled) return null;
  if (!active)
    return (
      <button type="button" onClick={() => setActive(true)}>
        Войти через Telegram
      </button>
    );

  async function check(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError('');
    try {
      if (attempt) {
        await submit({ action: 'verify', attempt, code });
        location.replace('/');
      } else {
        const response = await submit<{ attempt: string }>({ action: 'start', identifier });
        setAttempt(response.attempt);
      }
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : 'Не удалось войти.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={check}>
      {attempt ? (
        <>
          <p>Если вход через Telegram настроен, код придёт на привязанный номер.</p>
          <Code value={code} onChange={setCode} />
        </>
      ) : (
        <label>
          Логин IT Map или номер телефона
          <input
            className="field"
            autoComplete="username"
            value={identifier}
            onChange={(event) => setIdentifier(event.target.value)}
            required
          />
        </label>
      )}
      {error && <div role="alert">{error}</div>}
      <button type="submit" disabled={busy}>
        {attempt ? 'Подтвердить код' : 'Запросить код'}
      </button>
      {attempt && (
        <button
          type="button"
          disabled={busy}
          onClick={() => {
            setAttempt('');
            setCode('');
            setError('');
          }}
        >
          Запросить новый код
        </button>
      )}
      <button type="button" disabled={busy} onClick={() => setActive(false)}>
        Вернуться к входу по паролю
      </button>
    </form>
  );
}

function Code({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  return (
    <label>
      Код из Telegram
      <input
        className="field"
        inputMode="numeric"
        autoComplete="one-time-code"
        pattern="[0-9]{6}"
        maxLength={6}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        required
      />
    </label>
  );
}

export function TelegramProfile() {
  const { data } = useApi<Status>('/api/session/telegram');
  const [attempt, setAttempt] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');

  if (!data?.enabled) return null;

  async function update(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = new FormData(form);
    const action = (event.nativeEvent as SubmitEvent).submitter?.getAttribute('value');
    setBusy(true);
    setMessage('');
    try {
      if (attempt) {
        await submit({ action: 'confirm', attempt, code });
        setAttempt('');
        setCode('');
        setMessage('Номер привязан.');
      } else if (action === 'unlink') {
        await submit({ action: 'unlink', password: String(values.get('password')) });
        form.reset();
        setMessage('Номер отвязан.');
      } else {
        const response = await submit<{ attempt: string }>({
          action: 'bind',
          phone: String(values.get('phone')),
          password: String(values.get('password')),
          consent: values.get('consent') === 'on',
        });
        form.reset();
        setAttempt(response.attempt);
        setMessage('Введите код, полученный в Telegram.');
      }
      invalidate((key) => key === '/api/session/telegram');
    } catch (failure) {
      setMessage(failure instanceof Error ? failure.message : 'Не удалось изменить привязку.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <article className="settings-card">
      <h2>Вход через Telegram</h2>
      <p>{data.phone ? 'Номер привязан: ' + data.phone : 'Номер пока не привязан.'}</p>
      {data.pendingPhone && (
        <p>
          Администратор предложил номер {data.pendingPhone}. Введите его целиком и подтвердите
          кодом.
        </p>
      )}
      <form aria-label="Привязка Telegram" onSubmit={update}>
        {attempt ? (
          <Code value={code} onChange={setCode} />
        ) : (
          <>
            <label>
              <span>Пароль IT Map</span>
              <input name="password" type="password" autoComplete="current-password" required />
            </label>
            <label>
              <span>Номер с кодом страны</span>
              <input name="phone" type="tel" autoComplete="tel" placeholder="+…" required />
            </label>
            <label>
              <input name="consent" type="checkbox" required />
              Согласен получать коды входа в Telegram
            </label>
          </>
        )}
        <div className="settings-actions">
          <button className="settings-button" type="submit" disabled={busy}>
            {attempt ? 'Подтвердить код' : data.phone ? 'Заменить номер' : 'Привязать номер'}
          </button>
          {attempt ? (
            <button type="button" disabled={busy} onClick={() => setAttempt('')}>
              Отмена
            </button>
          ) : data.phone ? (
            <button
              className="settings-button secondary"
              name="action"
              value="unlink"
              type="submit"
              formNoValidate
              disabled={busy}
            >
              Отвязать номер
            </button>
          ) : null}
        </div>
      </form>
      {message && <p role="status">{message}</p>}
    </article>
  );
}
