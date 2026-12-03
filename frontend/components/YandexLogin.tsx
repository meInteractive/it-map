import { useState, type FormEvent } from 'react';
import { request, useApi } from '../api/client';

const endpoint = '/api/session/yandex';
type Status = { enabled: boolean; linked: boolean };
type Action = 'login' | 'bind' | 'unlink';

function submit(action: Action, password = '') {
  return request<{ url?: string }>(endpoint, {
    method: 'POST',
    body: new URLSearchParams({ action, password }),
  });
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : 'Яндекс ID временно недоступен.';
}

export function YandexLogin() {
  const { data } = useApi<Status>(endpoint);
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
  const { data, error: loadError } = useApi<Status>(endpoint);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(() =>
    new URLSearchParams(location.search).get('yandex') === 'failed'
      ? 'Не удалось привязать Яндекс ID. Проверьте, что этот аккаунт Яндекса ещё не привязан.'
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
    <article className="settings-card">
      <h2>Яндекс ID</h2>
      {loadError && <p role="alert">{errorMessage(loadError)}</p>}
      {data?.enabled && (
        <>
          <p>
            {data.linked
              ? 'Яндекс ID привязан.'
              : 'Привяжите Яндекс ID, чтобы использовать его для входа в IT Map.'}
          </p>
          <form onSubmit={change}>
            <label>
              Текущий пароль IT Map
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
    </article>
  );
}
