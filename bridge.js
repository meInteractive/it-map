"use strict";
(() => {
  // shared/hh-extension-protocol.ts
  var hhExtensionDevOrigin = "https://m-dev.startmobile.us";
  var hhExtensionPing = "itmap:hh-extension:ping";
  var hhExtensionPong = "itmap:hh-extension:pong";
  var hhExtensionProtocol = 1;
  function isHHExtensionNonce(value) {
    return typeof value === "string" && /^[a-f0-9-]{36}$/.test(value);
  }

  // extensions/hh-applicant/bridge.ts
  window.addEventListener("message", (event) => {
    if (window.top !== window || location.origin !== hhExtensionDevOrigin || event.source !== window || event.origin !== hhExtensionDevOrigin || event.data?.type !== hhExtensionPing || !isHHExtensionNonce(event.data.nonce)) return;
    window.postMessage({
      type: hhExtensionPong,
      nonce: event.data.nonce,
      protocol: hhExtensionProtocol
    }, hhExtensionDevOrigin);
  });
})();
