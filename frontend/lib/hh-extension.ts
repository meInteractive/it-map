import {
  hhExtensionDevOrigin,
  hhExtensionPing,
  hhExtensionPong,
  hhExtensionProtocol,
} from '../../shared/hh-extension-protocol';

type HHExtensionConnection = 'connected' | 'no_reply' | 'runtime_unavailable' | 'protocol_mismatch';

export function checkHHExtensionConnection(): Promise<HHExtensionConnection> {
  const nonce = crypto.randomUUID();
  return new Promise((resolve) => {
    let failure: HHExtensionConnection = 'no_reply';

    function finish(result: HHExtensionConnection) {
      window.clearTimeout(timeout);
      window.clearInterval(retry);
      window.removeEventListener('message', receive);
      resolve(result);
    }
    function receive(event: MessageEvent) {
      if (
        event.source !== window ||
        event.origin !== hhExtensionDevOrigin ||
        event.data?.type !== hhExtensionPong ||
        event.data.nonce !== nonce
      )
        return;

      if (event.data.protocol === hhExtensionProtocol) {
        finish('connected');
      } else if (typeof event.data.protocol === 'number') {
        failure = 'protocol_mismatch';
      } else if (event.data.runtimeUnavailable === true && failure === 'no_reply') {
        failure = 'runtime_unavailable';
      }
    }
    function sendPing() {
      window.postMessage({ type: hhExtensionPing, nonce }, hhExtensionDevOrigin);
    }

    const timeout = window.setTimeout(() => finish(failure), 5000);
    const retry = window.setInterval(sendPing, 1250);
    window.addEventListener('message', receive);
    sendPing();
  });
}

export const hhExtensionConnectionErrors = {
  no_reply:
    'Нет связи с расширением HH в этой вкладке. Проверьте его доступ к сайту IT Map в Chrome и обновите вкладку.',
  runtime_unavailable:
    'Скрипт расширения HH в этой вкладке не смог связаться с фоновым процессом. Обновите вкладку IT Map.',
  protocol_mismatch:
    'Версия расширения HH несовместима с IT Map. Установите актуальную сборку и обновите вкладку.',
};
