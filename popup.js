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
    if (hasVisible('input[autocomplete="one-time-code"], input[autocomplete="current-password"], a[data-qa~="mainmenu_loginButton"][href^="/account/login"]')) return "login";
    const signedIn = hasVisible('a[href="/account/logout"], form[action="/account/logout"], [data-qa="mainmenu_applicantProfile"]');
    const action2 = Array.from(document.querySelectorAll('[data-qa~="vacancy-response-link-top"]')).find((element) => visible(element) && !element.matches(':disabled,[aria-disabled="true"]'));
    if (!action2) return "no_button";
    if (focus) {
      action2.scrollIntoView({ block: "center" });
      action2.focus();
    }
    return signedIn ? "ready" : "button_found";
  }

  // extensions/hh-applicant/popup.ts
  var status = document.querySelector("#status");
  var action = document.querySelector("#focus-apply");
  var labels = {
    wrong_page: "\u041E\u0442\u043A\u0440\u043E\u0439\u0442\u0435 \u043A\u0430\u0440\u0442\u043E\u0447\u043A\u0443 \u0432\u0430\u043A\u0430\u043D\u0441\u0438\u0438 \u043D\u0430 hh.ru \u0438 \u0441\u043D\u043E\u0432\u0430 \u043D\u0430\u0436\u043C\u0438\u0442\u0435 \u043D\u0430 \u0437\u043D\u0430\u0447\u043E\u043A \u0440\u0430\u0441\u0448\u0438\u0440\u0435\u043D\u0438\u044F.",
    login: "\u0417\u0430\u0432\u0435\u0440\u0448\u0438\u0442\u0435 \u0432\u0445\u043E\u0434 \u043D\u0430 HH \u0438 \u043E\u0442\u043A\u0440\u043E\u0439\u0442\u0435 \u0440\u0430\u0441\u0448\u0438\u0440\u0435\u043D\u0438\u0435 \u0437\u0430\u043D\u043E\u0432\u043E.",
    challenge: "HH \u0437\u0430\u043F\u0440\u043E\u0441\u0438\u043B \u0434\u043E\u043F\u043E\u043B\u043D\u0438\u0442\u0435\u043B\u044C\u043D\u0443\u044E \u043F\u0440\u043E\u0432\u0435\u0440\u043A\u0443. \u0417\u0430\u0432\u0435\u0440\u0448\u0438\u0442\u0435 \u0435\u0451 \u043D\u0430 \u0441\u0430\u0439\u0442\u0435 HH.",
    ready: "\u0412\u0445\u043E\u0434 \u0438 \u043A\u043D\u043E\u043F\u043A\u0430 \u043E\u0442\u043A\u043B\u0438\u043A\u0430 \u043D\u0430\u0439\u0434\u0435\u043D\u044B. \u041F\u0440\u043E\u0432\u0435\u0440\u044C\u0442\u0435 \u0440\u0435\u0437\u044E\u043C\u0435 \u0438 \u043F\u043E\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u0435 \u043E\u0442\u043F\u0440\u0430\u0432\u043A\u0443 \u043D\u0430 HH.",
    button_found: "\u041A\u043D\u043E\u043F\u043A\u0430 \u043D\u0430\u0439\u0434\u0435\u043D\u0430. \u041F\u0440\u043E\u0432\u0435\u0440\u044C\u0442\u0435 \u0432\u0445\u043E\u0434 \u0438 \u043F\u043E\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u0435 \u043E\u0442\u043A\u043B\u0438\u043A \u043D\u0430 HH.",
    no_button: "\u041D\u0430 \u043E\u0442\u043A\u0440\u044B\u0442\u043E\u0439 \u0432\u0430\u043A\u0430\u043D\u0441\u0438\u0438 \u043D\u0435 \u043D\u0430\u0439\u0434\u0435\u043D\u0430 \u0434\u043E\u0441\u0442\u0443\u043F\u043D\u0430\u044F \u043A\u043D\u043E\u043F\u043A\u0430 \u043E\u0442\u043A\u043B\u0438\u043A\u0430.",
    unverified: "\u041D\u0435 \u0443\u0434\u0430\u043B\u043E\u0441\u044C \u043F\u0440\u043E\u0432\u0435\u0440\u0438\u0442\u044C \u043E\u0442\u043A\u0440\u044B\u0442\u0443\u044E \u0432\u043A\u043B\u0430\u0434\u043A\u0443. \u041E\u0431\u043D\u043E\u0432\u0438\u0442\u0435 \u0432\u0430\u043A\u0430\u043D\u0441\u0438\u044E \u0438 \u043E\u0442\u043A\u0440\u043E\u0439\u0442\u0435 \u0440\u0430\u0441\u0448\u0438\u0440\u0435\u043D\u0438\u0435 \u0441\u043D\u043E\u0432\u0430."
  };
  async function inspect(focus) {
    action.disabled = true;
    try {
      const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
      const id = vacancyID(tab?.url ?? "");
      const state = tab?.id && id ? (await chrome.scripting.executeScript({ target: { tabId: tab.id }, func: inspectVacancy, args: [id, focus] }))[0]?.result : "wrong_page";
      const result = state ?? "unverified";
      status.textContent = labels[result];
      const canFocus = result === "ready" || result === "button_found";
      action.hidden = !canFocus;
      if (focus && canFocus) window.close();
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
