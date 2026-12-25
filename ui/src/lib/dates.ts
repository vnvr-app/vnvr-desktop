// Dates are written the way the app's language writes them, not the way the
// computer's region does: 22/12/2026 in Vietnamese, 12/22/2026 in English.

type When = Date | number | string;

const valid = (at: When): Date | null => {
  const d = new Date(at);
  return Number.isNaN(d.getTime()) ? null : d;
};

/** The day in figures, with the year. Empty when `at` is no date. */
export function dayLabel(at: When, lang: string): string {
  const d = valid(at);
  return d ? new Intl.DateTimeFormat(lang, { day: '2-digit', month: '2-digit', year: 'numeric' }).format(d) : '';
}

/** Hours and minutes, with seconds when asked. */
export function clockLabel(at: When, lang: string, seconds = false): string {
  const d = valid(at);
  return d ? new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit', second: seconds ? '2-digit' : undefined }).format(d) : '';
}
