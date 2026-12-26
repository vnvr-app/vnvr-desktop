import { isWeb } from '../core/platform.ts';
import { t } from './i18n.svelte.ts';

/** The button that shows a saved file: the desktop app selects it in its
 *  folder, a browser on a server downloads it. */
export const revealLabel = () => (isWeb ? t('Download') : t('Show in folder'));
