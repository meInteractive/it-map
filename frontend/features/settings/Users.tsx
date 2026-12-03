import { useState } from 'react';
import { mutate, useApi } from '../../api/client';
import { ActionForm, Field, State } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';

interface DirectoryUser {
  login: string;
  name: string;
  role: 'admin' | 'user';
  phone: string;
  pendingPhone: string;
}

interface DirectoryView {
  users: DirectoryUser[];
  phoneChanges: boolean;
}

function AddUser() {
  const [login, setLogin] = useState('');
  const [role, setRole] = useState('user');
  const [password, setPassword] = useState('');
  const [message, setMessage] = useState('');
  useDirty(!!(login || password || role !== 'user'));

  return (
    <article className="settings-card">
      <h2>Добавить пользователя</h2>
      <ActionForm
        lockWhileBusy
        onSubmit={async () => {
          setMessage('');
          await mutate('/api/session/users', 'POST', { login, role, password });
          setLogin('');
          setRole('user');
          setPassword('');
          setMessage('Пользователь добавлен.');
        }}
      >
        {(busy) => (
          <>
            <Field label="Логин">
              <input
                className="settings-input"
                value={login}
                onChange={(event) => setLogin(event.target.value)}
                minLength={3}
                maxLength={32}
                autoComplete="off"
                required
              />
            </Field>
            <Field label="Роль">
              <select value={role} onChange={(event) => setRole(event.target.value)}>
                <option value="user">Пользователь</option>
                <option value="admin">Администратор</option>
              </select>
            </Field>
            <Field label="Начальный пароль">
              <input
                className="settings-input"
                type="password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                autoComplete="new-password"
                minLength={12}
                maxLength={256}
                required
              />
            </Field>
            <button type="submit" className="settings-button" disabled={busy}>
              Добавить пользователя
            </button>
          </>
        )}
      </ActionForm>
      {message && <p role="status">{message}</p>}
    </article>
  );
}

function UserCard({
  user,
  phoneChanges,
  lastAdmin,
}: {
  user: DirectoryUser;
  phoneChanges: boolean;
  lastAdmin: boolean;
}) {
  const [phone, setPhone] = useState('');
  useDirty(!!phone);

  return (
    <article className="settings-card" aria-label={'Пользователь ' + user.login}>
      <h2>{user.name}</h2>
      <p>
        {user.login} · {user.role === 'admin' ? 'Администратор' : 'Пользователь'}
      </p>
      <p>Номер Telegram: {user.phone || 'не привязан'}</p>
      {user.pendingPhone && <p>Ожидает подтверждения: {user.pendingPhone}</p>}
      {phoneChanges && (
        <ActionForm
          lockWhileBusy
          onSubmit={async () => {
            await mutate('/api/session/users', 'PUT', { login: user.login, phone });
            setPhone('');
          }}
        >
          {(busy) => (
            <>
              <Field label="Новый номер Telegram">
                <input
                  className="settings-input"
                  type="tel"
                  placeholder="+…"
                  value={phone}
                  onChange={(event) => setPhone(event.target.value)}
                  maxLength={32}
                  required
                />
              </Field>
              <button type="submit" className="settings-button" disabled={busy}>
                Назначить номер для подтверждения
              </button>
            </>
          )}
        </ActionForm>
      )}
      {(user.phone || user.pendingPhone) && (
        <ActionForm
          onSubmit={async () => {
            if (window.confirm('Сбросить номер и завершить Telegram-сеансы пользователя?'))
              await mutate('/api/session/users', 'PUT', { login: user.login, resetPhone: true });
          }}
        >
          {(busy) => (
            <button type="submit" className="settings-button secondary" disabled={busy}>
              Сбросить привязку
            </button>
          )}
        </ActionForm>
      )}
      <ActionForm
        disabled={lastAdmin}
        onSubmit={async () => {
          if (window.confirm('Закрыть доступ пользователю ' + user.login + '?'))
            await mutate('/api/session/users', 'DELETE', { login: user.login });
        }}
      >
        {(busy) => (
          <button type="submit" className="settings-button secondary" disabled={busy}>
            Удалить пользователя
          </button>
        )}
      </ActionForm>
    </article>
  );
}

export default function Users() {
  const view = useApi<DirectoryView>('/api/session/users');
  const data = view.data;
  const admins = data?.users.filter((user) => user.role === 'admin').length || 0;

  return (
    <State loading={!view.data && view.loading} error={view.error}>
      {data && (
        <div className="settings-grid">
          <AddUser />
          {data.users.map((user) => (
            <UserCard
              key={user.login}
              user={user}
              phoneChanges={data.phoneChanges}
              lastAdmin={admins === 1 && user.role === 'admin'}
            />
          ))}
        </div>
      )}
    </State>
  );
}
