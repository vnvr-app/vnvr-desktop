export type Theme = 'system' | 'dark' | 'light';
export const THEMES: readonly Theme[] = ['system', 'dark', 'light'];

export function parseTheme(v: string | null | undefined): Theme {
  return THEMES.includes(v as Theme) ? (v as Theme) : 'system';
}

/** `system` follows the OS through the token CSS; the others pin data-theme on <html>. */
export function applyTheme(theme: Theme, root: HTMLElement = document.documentElement): void {
  if (theme === 'system') delete root.dataset.theme;
  else root.dataset.theme = theme;
  try {
    localStorage.setItem('vnvr.theme', theme);
  } catch {
    // ignore
  }
}
