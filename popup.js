"use strict";
(() => {
  // extensions/hh-applicant/vacancy.ts
  function vacancyID(value) {
    try {
      const url = new URL(value);
      if (url.origin !== "https://hh.ru" || url.username || url.password) return null;
      return /^\/vacancy\/([1-9][0-9]{0,11})\/?$/.exec(url.pathname)?.[1] ?? null;
    } catch {
      return null;
    }
  }
  function inspectVacancy(id, focus) {
    if (location.origin !== "https://hh.ru" || location.pathname !== "/vacancy/" + id && location.pathname !== "/vacancy/" + id + "/") return "wrong_page";
    const visible = (element) => element.getClientRects().length > 0;
    const hasVisible = (selector) => Array.from(document.querySelectorAll(selector)).some(visible);
    if (hasVisible('[data-qa*="captcha"], input[name="captcha"]')) return "challenge";
    if (hasVisible('input[autocomplete="one-time-code"], input[autocomplete="current-password"]')) return "login";
    if (!hasVisible('a[href="/account/logout"], form[action="/account/logout"], [data-qa="mainmenu_applicantProfile"]'))
      return "unverified";
    const actions = Array.from(document.querySelectorAll('[data-qa="vacancy-response-link-top"]')).filter((element) => visible(element) && !element.matches(':disabled,[aria-disabled="true"]'));
    if (actions.length !== 1) return "unverified";
    if (focus) {
      actions[0].scrollIntoView({ block: "center" });
      actions[0].focus();
    }
    return "ready";
  }

  // extensions/hh-applicant/popup.ts
  var status = document.querySelector("#status");
  var action = document.querySelector("#focus-apply");
  var labels = {
    wrong_page: "\u041E\u0442\u043A\u0440\u043E\u0439\u0442\u0435 \u043A\u0430\u0440\u0442\u043E\u0447\u043A\u0443 \u0432\u0430\u043A\u0430\u043D\u0441\u0438\u0438 \u043D\u0430 hh.ru \u0438 \u0441\u043D\u043E\u0432\u0430 \u043D\u0430\u0436\u043C\u0438\u0442\u0435 \u043D\u0430 \u0437\u043D\u0430\u0447\u043E\u043A \u0440\u0430\u0441\u0448\u0438\u0440\u0435\u043D\u0438\u044F.",
    login: "\u0417\u0430\u0432\u0435\u0440\u0448\u0438\u0442\u0435 \u0432\u0445\u043E\u0434 \u043D\u0430 HH \u0438 \u043E\u0442\u043A\u0440\u043E\u0439\u0442\u0435 \u0440\u0430\u0441\u0448\u0438\u0440\u0435\u043D\u0438\u0435 \u0437\u0430\u043D\u043E\u0432\u043E.",
    challenge: "HH \u0437\u0430\u043F\u0440\u043E\u0441\u0438\u043B \u0434\u043E\u043F\u043E\u043B\u043D\u0438\u0442\u0435\u043B\u044C\u043D\u0443\u044E \u043F\u0440\u043E\u0432\u0435\u0440\u043A\u0443. \u0417\u0430\u0432\u0435\u0440\u0448\u0438\u0442\u0435 \u0435\u0451 \u043D\u0430 \u0441\u0430\u0439\u0442\u0435 HH.",
    ready: "\u0412\u0445\u043E\u0434 \u0438 \u043A\u043D\u043E\u043F\u043A\u0430 \u043E\u0442\u043A\u043B\u0438\u043A\u0430 \u043D\u0430\u0439\u0434\u0435\u043D\u044B. \u041F\u0440\u043E\u0432\u0435\u0440\u044C\u0442\u0435 \u0440\u0435\u0437\u044E\u043C\u0435 \u0438 \u043F\u043E\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u0435 \u043E\u0442\u043F\u0440\u0430\u0432\u043A\u0443 \u043D\u0430 HH.",
    unverified: "\u041D\u0435 \u0443\u0434\u0430\u043B\u043E\u0441\u044C \u043F\u043E\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u044C \u0432\u0445\u043E\u0434 \u0438\u043B\u0438 \u043D\u0430\u0439\u0442\u0438 \u043A\u043D\u043E\u043F\u043A\u0443 \u043E\u0442\u043A\u043B\u0438\u043A\u0430. \u041F\u0440\u043E\u0432\u0435\u0440\u044C\u0442\u0435 \u0441\u0442\u0440\u0430\u043D\u0438\u0446\u0443 HH."
  };
  async function inspect(focus) {
    action.disabled = true;
    try {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      const id = vacancyID(tab?.url ?? "");
      const state = tab?.id && id ? (await chrome.scripting.executeScript({ target: { tabId: tab.id }, func: inspectVacancy, args: [id, focus] }))[0]?.result : "wrong_page";
      const result = state ?? "unverified";
      status.textContent = labels[result];
      action.hidden = result !== "ready";
      if (focus && result === "ready") window.close();
    } catch {
      status.textContent = labels.unverified;
      action.hidden = true;
    } finally {
      action.disabled = false;
    }
  }
  action.addEventListener("click", () => void inspect(true));
  void inspect(false);
})();
