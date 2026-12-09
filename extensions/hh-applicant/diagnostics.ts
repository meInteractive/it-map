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
