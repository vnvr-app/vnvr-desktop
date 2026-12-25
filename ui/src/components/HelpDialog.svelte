<script lang="ts">
  // Help: user guide, setup again, diagnostics to copy or attach to a problem
  // report, and the keyboard shortcuts. Nothing is sent anywhere from here.
  import Dialog from './Dialog.svelte';
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import { shortcuts, diagnostics, guideUrl, issueUrl } from '../lib/help.ts';
  import { openExternal, platformName } from '../core/index.ts';
  import { version as appVersion } from '../../package.json';
  import BookOpen from '@lucide/svelte/icons/book-open';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import { copyText } from '../lib/clipboard.ts';
  import ClipboardCopy from '@lucide/svelte/icons/clipboard-copy';
  import Bug from '@lucide/svelte/icons/bug';
  import Check from '@lucide/svelte/icons/check';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let diag = $state('');
  /** Feedback shown in the dialog: toasts sit under the modal's backdrop. */
  let copied = $state(false);
  let openError = $state('');

  async function build(): Promise<string> {
    let platform: string | null = null;
    try {
      platform = await platformName();
    } catch {
      // Fall back to the browser's view of the OS.
    }
    let clients = null;
    if (app.hub?.role === 'hub') {
      try {
        clients = await app.core!.hubClients();
      } catch {
        clients = null;
      }
    }
    return diagnostics({
      appVersion,
      hello: app.hello,
      platform: platform ?? browserPlatform(),
      language: app.language,
      devices: app.devices,
      hub: app.hub,
      hubClients: clients,
      recording: app.recording,
      coreError: app.coreError,
      mock: app.mock,
    });
  }

  function browserPlatform(): string {
    const ua = navigator.userAgent;
    return /Windows/.test(ua) ? 'windows' : /Mac OS X/.test(ua) ? 'macos' : /Linux/.test(ua) ? 'linux' : 'unknown';
  }

  $effect(() => {
    if (app.helpOpen) void build().then((d) => (diag = d));
  });

  async function copy() {
    const text = diag || (await build());
    await copyText(text);
    copied = true;
    setTimeout(() => (copied = false), 2000);
  }

  async function open(url: string) {
    openError = '';
    try {
      await openExternal(url);
    } catch (e) {
      openError = t('Could not open the browser: {error}', { error: errorText(e) });
    }
  }

  async function report() {
    const text = diag || (await build());
    const body = `### What happened\n\n\n### What you expected\n\n\n### Steps to reproduce\n\n1. \n\n### Diagnostics\n\n\`\`\`\n${text}\n\`\`\`\n`;
    await open(issueUrl('', body));
  }

  const groups = $derived(shortcuts(t));
</script>

<Dialog open={app.helpOpen} title={t('Help')} onclose={() => (app.helpOpen = false)}>
  <div class="app-help">
    <div class="app-help__actions">
      <button class="vn-btn vn-btn--lg" onclick={() => open(guideUrl(app.language))}><BookOpen />{t('Open the user guide')}</button>
      <button class="vn-btn vn-btn--lg" onclick={() => app.openSetup()}><RotateCcw />{t('Run setup again')}</button>
      <button class="vn-btn vn-btn--lg" onclick={copy} aria-live="polite">{#if copied}<Check />{t('Diagnostics copied.')}{:else}<ClipboardCopy />{t('Copy diagnostics')}{/if}</button>
      <button class="vn-btn vn-btn--lg" onclick={report}><Bug />{t('Report a problem')}</button>
    </div>
    {#if openError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{openError}</div></div>{/if}

    <section>
      <h3>{t('Diagnostics')}</h3>
      <textarea class="vn-input app-help__diag" readonly aria-label={t('Diagnostics')} value={diag}></textarea>
      <p class="app-help__privacy">{t('Versions, counts and modes only: no addresses, serial numbers, names or passwords. Report a problem opens a new issue on GitHub with this text filled in; nothing is sent until you submit it there.')}</p>
    </section>

    {#each groups as g (g.title)}
      <section>
        <h3>{g.title}</h3>
        {#if g.note}<p class="app-help__note">{g.note}</p>{/if}
        <table class="app-help__keys">
          <tbody>
            {#each g.items as s (s.label)}
              <tr>
                <td>
                  {#each s.keys as combo, i (i)}{#if i}<span class="app-help__or">/</span>{/if}{#each combo as part, j (j)}{#if j}<span class="app-help__plus">+</span>{/if}<kbd class="app-kbd">{part}</kbd>{/each}{/each}
                </td>
                <td>{s.label}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </section>
    {/each}
  </div>
</Dialog>
