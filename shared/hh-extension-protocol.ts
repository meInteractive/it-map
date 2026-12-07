export const hhExtensionDevOrigin = 'https://m-dev.startmobile.us';
export const hhExtensionPing = 'itmap:hh-extension:ping';
export const hhExtensionPong = 'itmap:hh-extension:pong';
export const hhExtensionProtocol = 1;

export function isHHExtensionNonce(value: unknown): value is string {
  return typeof value === 'string' && /^[a-f0-9-]{36}$/.test(value);
}

export const hhExtensionOpenVacancy = 'itmap:hh-extension:open-vacancy';
export const hhExtensionVacancyOpened = 'itmap:hh-extension:vacancy-opened';

export function isHHVacancyID(value: unknown): value is string {
  return typeof value === 'string' && /^[1-9][0-9]{0,11}$/.test(value);
}

export const hhExtensionOpenWithLetter = 'itmap:hh-extension:open-with-letter';
export const hhExtensionTakeLetter = 'itmap:hh-extension:take-letter';

export function isHHExtensionLetter(value: unknown): value is string {
  return typeof value === 'string' && value.length <= 20000 && !!value.trim();
}

export const hhExtensionStartApplication = 'itmap:hh-extension:start-application';

export function isHHCommandID(value: unknown): value is string {
  return typeof value === 'string' && /^[a-f0-9]{32}$/.test(value);
}

export const hhExtensionApplicationResult = 'itmap:hh-extension:application-result';

export function isHHBrowserResult(
  value: unknown,
): value is 'clicked' | 'blocked' | 'vacancy_unavailable' {
  return value === 'clicked' || value === 'blocked' || value === 'vacancy_unavailable';
}

export const hhExtensionStartWithLetter = 'itmap:hh-extension:start-with-letter';
export const hhExtensionReserveLetter = 'itmap:hh-extension:reserve-letter';

export const hhExtensionClaimApplication = 'itmap:hh-extension:claim-application';

export const hhExtensionTrace = 'itmap:hh-extension:trace';

const hhTraceStages = [
  'prepared',
  'already_reserved',
  'handoff_sent',
  'handoff_no_ack',
  'handoff_runtime_unavailable',
  'handoff_open_failed',
  'worker_received',
  'worker_tab_create_failed',
  'worker_draft_store_failed',
  'worker_tab_navigate_failed',
  'bridge_received',
  'tab_opened',
  'tab_open_failed',
  'hh_script_ready',
  'profile_unverified',
  'login_required',
  'vacancy_unavailable',
  'challenge',
  'button_missing',
  'already_delivered',
  'ready_to_click',
  'claim_accepted',
  'claim_denied',
  'clicked',
  'action_blocked',
  'resume_delivered',
  'letter_opener_clicked',
  'application_letter_dialog',
  'application_letter_submit_clicked',
  'letter_filled',
  'letter_send_clicked',
  'letter_timeout',
  'letter_stopped',
] as const;

export function isHHTraceStage(value: unknown): value is (typeof hhTraceStages)[number] {
  return typeof value === 'string' && (hhTraceStages as readonly string[]).includes(value);
}

export const hhExtensionDraftQuestions = 'itmap:hh-extension:draft-questions';
