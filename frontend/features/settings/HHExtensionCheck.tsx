import { useState } from 'react';
import {
  hhExtensionDevOrigin,
  hhExtensionPing,
  hhExtensionPong,
  hhExtensionProtocol,
} from '../../../shared/hh-extension-protocol';

function checkConnection(): Promise<boolean> {
  const nonce = crypto.randomUUID();
  return new Promise((resolve) => {
    function finish(connected: boolean) {
      window.clearTimeout(timeout);
      window.removeEventListener('message', receive);
      resolve(connected);
    }
    function receive(event: MessageEvent) {
      if (
        event.source === window &&
        event.origin === hhExtensionDevOrigin &&
        event.data?.type === hhExtensionPong &&
        event.data.nonce === nonce
      ) {
        finish(event.data.protocol === hhExtensionProtocol);
      }
    }
    const timeout = window.setTimeout(() => finish(false), 1500);
    window.addEventListener('message', receive);
    window.postMessage({ type: hhExtensionPing, nonce }, hhExtensionDevOrigin);
  });
}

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
              setMessage(
                (await checkConnection())
                  ? 'Расширение отвечает. Вход на HH проверяется отдельно.'
                  : 'Расширение не ответило. Проверьте, что оно включено, и обновите страницу.',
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
