import {
  hhExtensionDevOrigin,
  hhExtensionOpenVacancy,
  isHHVacancyID,
} from '../../shared/hh-extension-protocol';

declare const chrome: {
  tabs: { create(options: { url: string }): Promise<unknown> };
  runtime: {
    onMessage: {
      addListener(listener: (
        message: { type?: unknown; vacancyID?: unknown } | null,
        sender: { origin?: string; frameId?: number; tab?: { id?: number } },
        respond: (opened: boolean) => void,
      ) => true | undefined): void;
    };
  };
};

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (
    sender.origin !== hhExtensionDevOrigin ||
    sender.frameId !== 0 ||
    sender.tab?.id == null ||
    message?.type !== hhExtensionOpenVacancy ||
    !isHHVacancyID(message.vacancyID)
  ) return;
  void chrome.tabs.create({ url: 'https://hh.ru/vacancy/' + message.vacancyID })
    .then(() => respond(true), () => respond(false));
  return true;
});
