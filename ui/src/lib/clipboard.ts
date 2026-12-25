/** Puts text on the clipboard. Call it straight from a click. */
export async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // Older webviews: copy through a hidden text area.
    const ta = document.createElement('textarea');
    ta.value = text;
    (document.querySelector('dialog[open]:last-of-type') ?? document.body).append(ta);
    ta.select();
    document.execCommand('copy');
    ta.remove();
  }
}
