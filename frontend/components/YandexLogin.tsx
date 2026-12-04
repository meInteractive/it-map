import { useState, type FormEvent } from 'react';
import { request, useApi } from '../api/client';

type Status = { enabled: boolean; linked: boolean };
type Action = 'login' | 'bind' | 'unlink';

function submit(action: Action, password = '') {
  return request<{ url?: string }>('/api/session/yandex', {
    method: 'POST',
    body: new URLSearchParams({ action, password }),
  });
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : 'Яндекс ID временно недоступен.';
}

export function YandexLogin() {
  const { data } = useApi<Status>('/api/session/yandex');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(() =>
    new URLSearchParams(location.search).get('yandex') === 'failed'
      ? 'Не удалось войти через Яндекс ID. Проверьте привязку или войдите по паролю.'
      : '',
  );
  if (!data?.enabled) return null;

  async function login() {
    setBusy(true);
    setError('');
    try {
      const result = await submit('login');
      if (result.url) location.assign(result.url);
    } catch (failure) {
      setError(errorMessage(failure));
      setBusy(false);
    }
  }

  return (
    <>
      {error && <p role="alert">{error}</p>}
      <button type="button" onClick={login} disabled={busy}>
        Войти через Яндекс ID
      </button>
    </>
  );
}

export function YandexProfile() {
  const { data, error: loadError } = useApi<Status>('/api/session/yandex');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(() =>
    new URLSearchParams(location.search).get('yandex') === 'failed'
      ? 'Не удалось привязать Яндекс ID. Начните привязку заново из настроек аккаунта.'
      : '',
  );
  if (!data?.enabled && !loadError) return null;

  async function change(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const password = String(new FormData(form).get('password') ?? '');
    setError('');
    setBusy(true);
    try {
      const result = await submit(data?.linked ? 'unlink' : 'bind', password);
      if (result.url) {
        location.assign(result.url);
        return;
      }
      location.replace('/settings');
    } catch (failure) {
      setError(errorMessage(failure));
    }
    setBusy(false);
  }

  return (
    <section className="account-settings-section" aria-label="Яндекс ID">
      <h3>Яндекс ID</h3>
      {loadError && <p role="alert">{errorMessage(loadError)}</p>}
      {data?.enabled && (
        <>
          <p>
            {data.linked
              ? 'Яндекс ID привязан.'
              : 'Привяжите Яндекс ID, чтобы использовать его для входа в IT Map.'}
          </p>
          <form className="account-settings-form" onSubmit={change}>
            <label className="account-settings-field">
              <span>Текущий пароль IT Map</span>
              <input
                className="settings-input"
                name="password"
                type="password"
                autoComplete="current-password"
                required
              />
            </label>
            {error && <p role="alert">{error}</p>}
            <button type="submit" className="settings-button" disabled={busy}>
              {data.linked ? 'Отвязать Яндекс ID' : 'Привязать Яндекс ID'}
            </button>
          </form>
        </>
      )}
    </section>
  );
}
