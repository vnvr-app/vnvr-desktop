// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
export type SurveyRow = { place: string; host: string; sent: number; received: number; ms?: number; at: number };

/** Lost tries or over 100 ms is weak; over 30 ms is fair. */
export const signal = (r: Pick<SurveyRow, 'sent' | 'received' | 'ms'>): 'good' | 'fair' | 'weak' =>
  r.received < r.sent || (r.ms ?? 0) > 100 ? 'weak' : (r.ms ?? 0) > 30 ? 'fair' : 'good';
