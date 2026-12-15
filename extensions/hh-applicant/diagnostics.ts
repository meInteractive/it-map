export const diagnosticsKey = 'hh-diagnostics-v1';
export const diagnosticsProbe = 'itmap:hh-extension:diagnostics-probe';

export type DiagnosticEvent = {
  at: string;
  version: string;
  stage: string;
  commandId?: string;
};

export const questionFillReport = 'itmap:hh-extension:question-fill-report';
export const reserveQuestionSubmit = 'itmap:hh-extension:reserve-question-submit';
export const questionFillStages = [
  'auto_questions_filled',
  'auto_questions_no_supported_fields',
  'questionnaire_submit_clicked',
  'questionnaire_submit_not_ready',
  'questionnaire_submit_denied',
  'questions_changed',
  'model_requests_review',
  'empty_model_answer',
  'missing_answer',
  'duplicate_answer',
  'draft_failed',
  'choice_options_ambiguous',
  'choice_prompt_missing',
  'text_prompt_missing',
  'checkbox_group_manual',
  'unknown_question_index',
  'answer_does_not_match_option',
  'choice_already_selected_or_unavailable',
  'choice_rejected_by_form',
  'field_already_filled',
  'field_unavailable',
  'answer_exceeds_field_limit',
  'answer_rejected_by_field',
  'wrong_vacancy',
  'login_or_challenge',
  'question_heading_count',
  'question_container_unavailable',
  'full_page_landmarks_missing',
  'question_too_long',
  'duplicate_or_too_many_questions',
] as const;

export function isQuestionFillStage(stage: unknown): stage is typeof questionFillStages[number] {
  return questionFillStages.some((allowed) => allowed === stage);
}

declare const chrome: { storage: { local: { set(value: Record<string, unknown>): Promise<void> } } };
export const questionnaireKey = 'hh-last-questionnaire-v1';

// В журнал попадают только номера полей, коды причин и идентификатор модели.
export async function recordQuestionnaire(
  scan: { numbers: number[]; issues: { question: number; reason: string }[] },
  model?: string,
  failure?: 'questions_changed' | 'draft_failed',
) {
  const issues = scan.issues.filter(item => isQuestionFillStage(item.reason))
    .map(({ question, reason }) => ({ question, reason }));
  if (failure) for (const question of scan.numbers) issues.push({ question, reason: failure });
  await chrome.storage.local.set({
    [questionnaireKey]: {
      at: new Date().toISOString(),
      model: typeof model === 'string' && /^[\w.:/+@-]{1,200}$/.test(model) ? model : null,
      issues: issues.slice(0, 100),
      requested: scan.numbers.length,
    },
  }).catch(() => {});
}
