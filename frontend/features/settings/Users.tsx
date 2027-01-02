import { useState } from 'react';
import { mutate, useApi } from '../../api/client';
import { ActionForm, Field, State } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';

interface DirectoryUser {
  login: string;
  name: string;
  role: 'admin' | 'user';
}

interface DirectoryView {
  users: DirectoryUser[];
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

function SetPassword({
  login,
  onCancel,
  onSaved,
}: {
  login: string;
  onCancel: () => void;
  onSaved: () => void;
}) {
  const [password, setPassword] = useState('');
  useDirty(password.length > 0);

  return (
    <ActionForm
      lockWhileBusy
      onSubmit={async () => {
        await mutate('/api/session/users', 'PATCH', { login, password });
        onSaved();
      }}
    >
      {(busy) => (
        <>
          <Field label="Новый пароль">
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
            Сохранить пароль
          </button>
          <button
            type="button"
            className="settings-button secondary"
            onClick={onCancel}
            disabled={busy}
          >
            Отмена
          </button>
        </>
      )}
    </ActionForm>
  );
}

function UserCard({ user, lastAdmin }: { user: DirectoryUser; lastAdmin: boolean }) {
  const [editingPassword, setEditingPassword] = useState(false);
  const [message, setMessage] = useState('');
  return (
    <article className="settings-card" aria-label={'Пользователь ' + user.login}>
      <h2>{user.name}</h2>
      <p>
        {user.login} · {user.role === 'admin' ? 'Администратор' : 'Пользователь'}
      </p>
      {editingPassword ? (
        <SetPassword
          login={user.login}
          onCancel={() => setEditingPassword(false)}
          onSaved={() => {
            setEditingPassword(false);
            setMessage('Пароль сохранён.');
          }}
        />
      ) : (
        <button
          type="button"
          className="settings-button secondary"
          onClick={() => {
            setMessage('');
            setEditingPassword(true);
          }}
        >
          Установить пароль
        </button>
      )}
      {message && <p role="status">{message}</p>}
      <ActionForm
        disabled={lastAdmin || editingPassword}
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
              lastAdmin={admins === 1 && user.role === 'admin'}
            />
          ))}
        </div>
      )}
    </State>
  );
}
