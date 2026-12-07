export const diagnosticsKey = 'hh-diagnostics-v1';
export const diagnosticsProbe = 'itmap:hh-extension:diagnostics-probe';

export type DiagnosticEvent = {
  at: string;
  version: string;
  stage: string;
  commandId?: string;
};
