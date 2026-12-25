// Puts a page back where it was scrolled when "Back" returns to it. Its lists
// load after it mounts, so it waits until there is enough to scroll.
import { app } from './app.svelte.ts';

export function keepScroll(node: HTMLElement) {
  node.dataset.keepScroll = '';
  const want = app.restoreScroll;
  app.restoreScroll = 0;
  if (!want) return {};
  const stop = () => {
    clearInterval(timer);
    node.removeEventListener('wheel', stop);
    node.removeEventListener('pointerdown', stop);
  };
  const started = Date.now();
  const timer = setInterval(() => {
    node.scrollTop = want;
    if (Math.abs(node.scrollTop - want) < 2 || Date.now() - started > 3000) stop();
  }, 50);
  // The user scrolling meanwhile wins.
  node.addEventListener('wheel', stop, { passive: true });
  node.addEventListener('pointerdown', stop);
  return { destroy: stop };
}
