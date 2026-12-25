<script lang="ts">
  // Step-by-step diagnostics of one device, with a report to send someone
  // that holds no address, login or serial number.
  import { app } from '../../../lib/app.svelte.ts';
  import { t } from '../../../lib/i18n.svelte.ts';
  import { toast } from '../../../lib/toast.svelte.ts';
  import { allowedData, reportText, tally, type Diagnosis, type Status, type Step } from '../../../lib/installer-shared/diag/report.ts';
  import type { SiteDevice } from '../../../lib/site/store.svelte.ts';
  import { failText, reason } from './text.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Copy from '@lucide/svelte/icons/copy';
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';

  let { device }: { device: SiteDevice } = $props();

  let result = $state<Diagnosis | null>(null);
  let error = $state('');
  let busy = $state(false);

  async function run() {
    busy = true;
    error = '';
    result = null;
    const id = device.id;
    try {
      const r = await app.core!.site<Diagnosis>('field.diagnose', { deviceId: id });
      if (id === device.id) result = r;
    } catch (e) {
      error = failText(e);
    } finally {
      busy = false;
    }
  }
  // Again when another device is chosen, not when the book is read again.
  const id = $derived(device.id);
  $effect(() => {
    if (id) void run();
  });

  const NAMES: Record<string, () => string> = {
    network: () => t('This computer is on a network'),
    subnet: () => t('Same network as the device'),
    reach: () => t('The device answers'),
    ports: () => t('Service ports'),
    onvif: () => t('ONVIF service'),
    login: () => t('Sign-in'),
    channels: () => t('Channels with video'),
    clock: () => t('Device time'),
    video: () => t('Video stream'),
    recording: () => t('Recording in the last hour'),
    password: () => t('Password'),
  };
  const BADGE: Record<Status, [string, () => string]> = {
    ok: ['vn-badge--ok', () => t('Passed')],
    warn: ['vn-badge--warn', () => t('Check this')],
    fail: ['vn-badge--danger', () => t('Failed')],
    skip: ['', () => t('Skipped')],
  };

  function detail(s: Step): string {
    const d = allowedData(s) as Record<string, never>;
    if (s.status === 'skip') return t('Not checked');
    switch (s.id) {
      case 'network': return s.status === 'ok' ? '' : t('No local network was found');
      case 'subnet': return s.status === 'ok' ? '' : t('The device is on another network than this computer');
      case 'reach': return d.received ? t('{received} of {sent} answers, {ms} ms', { received: d.received, sent: d.sent, ms: d.ms }) : t('No answer');
      case 'ports': {
        const list = (l: unknown) => (l as number[] | undefined)?.join(', ') || '–';
        return `${t('Open')}: ${list(d.open)} · ${t('Closed')}: ${list(d.closed)}`;
      }
      case 'onvif': return d.anonymous ? t('Answers without a password') : t('Asks for a password');
      case 'login': return s.status === 'ok' ? t('The password is accepted') : reason((s.data?.code as string) ?? '');
      case 'channels': return `${d.online}/${d.total}`;
      case 'clock':
        if (d.zoneDiffers) return t('Another time zone than this computer');
        return Math.abs(d.drift) <= 60 ? t('In step with this computer') : t('{count, plural, one {Off by # minute} other {Off by # minutes}}', { count: Math.round(Math.abs(d.drift) / 60) });
      case 'video': {
        const codec = (v?: string) => (v === 'failed' ? t('does not play') : v ? v.toUpperCase().replace('H', 'H.') : t('plays'));
        return [d.sub !== undefined ? `${t('Sub stream')}: ${codec(d.sub)}` : '', d.main !== undefined ? `${t('Main stream')}: ${codec(d.main)}` : ''].filter(Boolean).join(' · ');
      }
      case 'recording': return t('{ok} of {count} channels have recordings', { ok: d.footage, count: d.searched });
      case 'password': return d.strength === 'default' ? t('Still the factory password') : d.strength === 'weak' ? t('Easy to guess') : t('Not a factory or common password');
      default: return '';
    }
  }

  async function copy() {
    const text = reportText(result!, { app: 'desktop', system: navigator.platform, link: device.link === 'p2p' ? 'p2p' : 'address', at: new Date() });
    try {
      await navigator.clipboard.writeText(text);
      toast(t('Report copied.'));
    } catch {
      toast(t('Could not copy.'), { kind: 'danger' });
    }
  }
</script>

<div class="vn-col">
  {#if busy}<p role="status"><LoaderCircle class="app-spin vn-ico" /> {t('Checking…')}</p>{/if}
  {#if error}<div class="vn-banner vn-banner--danger" role="alert"><div>{error}</div></div>{/if}
  {#if result}
    <p>{t('{ok} passed · {warn} to check · {fail} failed · {skip} skipped', tally(result.steps))}</p>
    <div>
      {#each result.steps.filter((s) => NAMES[s.id]) as s, i (s.id)}
        {@const [badge, word] = BADGE[s.status] ?? BADGE.skip}
        <div class="vn-row">
          <div class="vn-row__main"><b>{i + 1}. {NAMES[s.id]()}</b><span>{detail(s)}</span></div>
          <span class="vn-badge {badge}">{word()}</span>
        </div>
      {/each}
    </div>
    <p class="app-inspector__note">{t('The report has no address, serial number, user name or password.')}</p>
  {/if}
  <div class="app-actions">
    {#if result}<button class="vn-btn vn-btn--primary" onclick={copy}><Copy />{t('Copy the report')}</button>{/if}
    <button class="vn-btn" disabled={busy} onclick={run}><RefreshCw />{t('Run again')}</button>
  </div>
</div>
