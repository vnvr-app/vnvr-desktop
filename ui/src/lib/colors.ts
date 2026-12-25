// Colour names of people and vehicles (ai.objects.list): words and swatches shared by the search panels.

import { t } from './i18n.svelte.ts';
import type { ColorName } from '../core/types.ts';

/** The swatch drawn next to a colour's name. */
export const SWATCHES: Record<ColorName, string> = {
  white: '#f2f2f2',
  black: '#1e1e20',
  grey: '#9a9ca0',
  red: '#c62828',
  orange: '#ef7d1a',
  yellow: '#f2cc2a',
  green: '#2e8b45',
  blue: '#2457c5',
  brown: '#7a4f2c',
  purple: '#9c3fa8',
};

/** A colour's name; 'unknown' is what infrared pictures give. */
export function colorLabel(c: ColorName | 'unknown' | undefined | ''): string {
  switch (c) {
    case 'white':
      return t('White', { context: 'colour' });
    case 'black':
      return t('Black', { context: 'colour' });
    case 'grey':
      return t('Grey / silver', { context: 'colour' });
    case 'red':
      return t('Red', { context: 'colour' });
    case 'orange':
      return t('Orange', { context: 'colour' });
    case 'yellow':
      return t('Yellow', { context: 'colour' });
    case 'green':
      return t('Green', { context: 'colour' });
    case 'blue':
      return t('Blue', { context: 'colour' });
    case 'brown':
      return t('Brown / beige', { context: 'colour' });
    case 'purple':
      return t('Pink / purple', { context: 'colour' });
    default:
      return t('Colour unknown');
  }
}

/** "White shirt, black trousers" style text of an object's colours. */
export function outfitLabel(kind: string, color?: ColorName | 'unknown', color2?: ColorName | 'unknown'): string {
  if (!color || color === 'unknown') return colorLabel('unknown');
  if (kind !== 'person') return colorLabel(color);
  if (!color2 || color2 === 'unknown') return t('Top: {color}', { color: colorLabel(color) });
  return t('Top: {color}, bottom: {color2}', { color: colorLabel(color), color2: colorLabel(color2) });
}
