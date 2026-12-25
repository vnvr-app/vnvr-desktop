import { currentLanguage } from '../../../lib/i18n.svelte.ts';

/** A number with the user's decimal sign. */
export function formatNumber(n: number, decimals = 0): string {
  const s = n.toFixed(decimals);
  return currentLanguage() === 'vi' ? s.replace('.', ',') : s;
}

/** What was typed in an optional number field; 0 means left empty. */
export const parseNumber = (s: string): number => Number(s.trim().replace(',', '.')) || 0;
