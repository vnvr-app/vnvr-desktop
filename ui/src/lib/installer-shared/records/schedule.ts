// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// The appointment of a booked project: a calendar day, stored as that day's local midnight.

/** Whole days from today to the appointment; negative once it has passed. */
export function daysUntil(at: number, now = Date.now()): number {
  const day = (ms: number) => {
    const d = new Date(ms);
    return Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  };
  return Math.round((day(at) - day(now)) / 86_400_000);
}
