import { useState } from 'react';
import { hhExtensionDevOrigin } from '../../../shared/hh-extension-protocol';
import { checkHHExtensionConnection, hhExtensionConnectionErrors } from '../../lib/hh-extension';

export function HHExtensionCheck() {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  if (typeof location === 'undefined' || location.origin !== hhExtensionDevOrigin) return null;
  return (
    <article className="settings-card">
      <h2>Расширение HH для Chrome</h2>
      <div className="settings-actions">
        <button
          type="button"
          className="settings-button secondary"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            setMessage('');
            try {
              const connection = await checkHHExtensionConnection();
              setMessage(
                connection === 'connected'
                  ? 'Расширение отвечает. Вход на HH проверяется отдельно.'
                  : hhExtensionConnectionErrors[connection],
              );
            } finally {
              setBusy(false);
            }
          }}
        >
          Проверить расширение
        </button>
      </div>
      {message && <p role="status">{message}</p>}
    </article>
  );
}
