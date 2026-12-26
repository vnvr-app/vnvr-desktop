<script lang="ts">
  import { isWeb } from '../core/platform.ts';
  import CardArt, { type CardPattern } from './CardArt.svelte';
  import StatsSwitch from './StatsSwitch.svelte';
  // First-run setup: language and theme, how to add the first devices, and how
  // this computer is used. Every step can be skipped; nothing turns on by itself.
  import { untrack } from 'svelte';
  import { t, LANGUAGES } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { THEMES, type Theme } from '../lib/theme.ts';
  import { SETUP_STEPS, type SetupStep, type SetupUse } from '../lib/setup.ts';
  import ScanSearch from '@lucide/svelte/icons/scan-search';
  import Keyboard from '@lucide/svelte/icons/keyboard';
  import Cloud from '@lucide/svelte/icons/cloud';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import Monitor from '@lucide/svelte/icons/monitor';
  import HardDriveDownload from '@lucide/svelte/icons/hard-drive-download';
  import Network from '@lucide/svelte/icons/network';
  import logoUrl from '../../design/logo/vnvr-icon-small.svg?url';

  let step = $state<SetupStep>('welcome');
  let use = $state<SetupUse>('view');
  let heading: HTMLElement | undefined = $state();
  // On by default; nothing is sent until the choice is saved on leaving the step.
  let sendStats = $state(true);
  const askStats = $derived(!!app.stats?.available && !app.stats.asked);
  const statsOffered = $derived(!!app.stats?.available);

  async function saveStats() {
    if (askStats) await app.setStats(sendStats);
  }

  const index = $derived(SETUP_STEPS.indexOf(step));
  const themeLabel = (th: Theme) => (th === 'dark' ? t('Dark') : th === 'light' ? t('Light') : t('System'));

  // Each time setup opens it starts from the first step.
  $effect(() => {
    if (!app.setupOpen) return;
    untrack(() => {
      step = 'welcome';
      use = app.hub?.role === 'hub' ? 'hub' : app.recording?.enabled ? 'record' : 'view';
    });
  });

  // The app behind setup takes no focus or clicks, and screen readers skip it.
  $effect(() => {
    const behind = [...document.querySelectorAll<HTMLElement>('.vn-topbar, .app-body, .app-alert')];
    for (const el of behind) el.inert = true;
    return () => {
      for (const el of behind) el.inert = false;
    };
  });

  // Move focus to the step title so screen readers announce the new step.
  $effect(() => {
    void step;
    heading?.focus();
  });

  function go(next: SetupStep) {
    void saveStats();
    step = next;
  }

  function add(tab: 'scan' | 'manual' | 'cloud') {
    // The Add device dialog opens over setup; setup waits on this step.
    app.openAddDevice(tab);
  }

  async function finish() {
    await saveStats();
    await app.finishSetup();
    if (use === 'hub') app.openHub('hub');
    else if (use === 'record') app.openSettings('recording');
    else app.page = app.devices.length ? 'live' : 'home';
  }

  async function skip() {
    await saveStats();
    await app.finishSetup();
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !app.addDeviceOpen) {
      e.preventDefault();
      void skip();
    }
  }

  const USES: { id: SetupUse; tone: 'teal' | 'indigo' | 'green'; pattern: CardPattern; icon: typeof Monitor; title: () => string; text: () => string; foot: () => string }[] = [
    { id: 'view', tone: 'teal', pattern: 'wall', icon: Monitor, title: () => t('Just view'), text: () => t('Watch live video and play back what the recorders keep.'), foot: () => t('Nothing is recorded here') },
    { id: 'record', tone: 'green', pattern: 'wave', icon: HardDriveDownload, title: () => t('Record on this computer too'), text: () => t('Keep a second copy of the cameras you choose on this computer.'), foot: () => t('Off until you turn it on') },
    { id: 'hub', tone: 'indigo', pattern: 'signal', icon: Network, title: () => t('Also be a Hub'), text: () => t('Let your phone and other computers view cameras through this one.'), foot: () => t('Remote access') },
  ];
</script>

<svelte:window onkeydown={onKey} />

<div class="app-setup" role="dialog" aria-modal="true" aria-labelledby="setup-title">
  <div class="app-setup__inner">
    <header class="app-setup__top" data-tauri-drag-region>
      <span class="vn-topbar__brand"><img class="vn-topbar__mark" src={logoUrl} alt="" width="28" height="28" />VNVR</span>
      <span class="app-setup__steps" aria-label={t('Step {step} of {count}', { step: index + 1, count: SETUP_STEPS.length })}>
        {#each SETUP_STEPS as s, i (s)}<span class="app-setup__dot" class:app-setup__dot--on={i <= index}></span>{/each}
      </span>
      <span class="app-spacer"></span>
      <button class="vn-btn vn-btn--ghost" onclick={skip}>{t('Skip setup')}</button>
    </header>

    <div class="app-setup__body">
      {#if step === 'welcome'}
        <p class="vn-text-overline app-setup__over">{t('Step {step} of {count}', { step: 1, count: 3 })}</p>
        <h1 id="setup-title" class="vn-text-display" tabindex="-1" bind:this={heading}>{t('Welcome to VNVR')}</h1>
        <p class="app-setup__lead">{t('View, play back and record your cameras and recorders on this computer. A few choices first; you can change all of them later in Settings.')}</p>
        <div class="vn-card app-setup__card">
          <div class="app-setting">
            <div class="app-setting__label" id="setup-lang"><b>{t('Language')}</b></div>
            <div class="vn-seg" role="group" aria-labelledby="setup-lang">
              {#each LANGUAGES as l (l.code)}
                <button aria-pressed={app.language === l.code} lang={l.code} onclick={() => void app.setLanguage(l.code)}>{l.name}</button>
              {/each}
            </div>
          </div>
          <div class="app-setting">
            <div class="app-setting__label" id="setup-theme"><b>{t('Theme')}</b><span>{t('Dark is easier on the eyes during long monitoring.')}</span></div>
            <div class="vn-seg" role="group" aria-labelledby="setup-theme">
              {#each THEMES as th (th)}
                <button aria-pressed={app.theme === th} onclick={() => void app.setTheme(th)}>{themeLabel(th)}</button>
              {/each}
            </div>
          </div>
          {#if statsOffered}
            <StatsSwitch id="setup-stats" checked={app.stats?.asked ? app.stats.enabled : sendStats}
              onchange={(on) => (app.stats?.asked ? void app.setStats(on) : (sendStats = on))} />
          {/if}
        </div>
      {:else if step === 'devices'}
        <p class="vn-text-overline app-setup__over">{t('Step {step} of {count}', { step: 2, count: 3 })}</p>
        <h1 id="setup-title" class="vn-text-display" tabindex="-1" bind:this={heading}>{t('Add your cameras')}</h1>
        <p class="app-setup__lead">{t('Add a recorder (NVR) to get all of its cameras at once, or add cameras one by one.')}</p>
        {#if app.devices.length}
          <div class="vn-banner app-setup__done" role="status">
            <CircleCheck />
            <div><b>{t('{count, plural, one {# device added.} other {# devices added.}}', { count: app.devices.length })}</b> {t('{count, plural, one {# camera is ready to watch.} other {# cameras are ready to watch.}}', { count: app.cameraCount })}</div>
          </div>
        {/if}
        <div class="app-setup__options">
          <button class="app-setup__option" onclick={() => add('scan')}>
            <ScanSearch class="vn-ico--lg" />
            <span class="app-setup__option-text">
              <b>{t('Find my cameras')}</b>
              <span>{t('Searches the networks this computer is on. Takes a few seconds; nothing is sent outside your network.')}</span>
            </span>
            <ChevronRight />
          </button>
          <button class="app-setup__option" onclick={() => add('manual')}>
            <Keyboard class="vn-ico--lg" />
            <span class="app-setup__option-text">
              <b>{t('Add by IP or RTSP')}</b>
              <span>{t('Type the address of a recorder or camera, or paste an RTSP stream address. Video stays on your network.')}</span>
            </span>
            <ChevronRight />
          </button>
          <button class="app-setup__option" onclick={() => add('cloud')}>
            <Cloud class="vn-ico--lg" />
            <span class="app-setup__option-text">
              <b>{t('Add via vendor cloud (serial)')}</b>
              <span>{t('For a recorder that is not on this network and has the vendor P2P turned on. Uses its serial number and password.')}</span>
            </span>
            <ChevronRight />
          </button>
        </div>
        <p class="app-setup__note">{t('The device password is stored encrypted on this computer and is never sent to VNVR.')}</p>
      {:else}
        <p class="vn-text-overline app-setup__over">{t('Step {step} of {count}', { step: 3, count: 3 })}</p>
        <h1 id="setup-title" class="vn-text-display" tabindex="-1" bind:this={heading}>{t('How will you use this computer?')}</h1>
        <p class="app-setup__lead">{t('Pick the closest one. It only decides where VNVR takes you next.')}</p>
        <div class="app-setup__uses" role="group" aria-label={t('How will you use this computer?')}>
          {#each USES as u (u.id)}
            <button class="vn-feature vn-feature--{u.tone}" aria-pressed={use === u.id} onclick={() => (use = u.id)}>
              <CardArt pattern={u.pattern} />
              <u.icon class="vn-ico--lg" />
              <h3>{u.title()}</h3>
              <p>{u.text()}</p>
              <span class="vn-feature__foot">{u.foot()}<span class="vn-feature__go"><ChevronRight /></span></span>
            </button>
          {/each}
        </div>
        <div class="vn-card app-setup__card">
          {#if use === 'view'}
            <p>{t('VNVR shows live video and plays back the recordings kept by your recorders. Nothing is recorded on this computer, and it can sleep as usual.')}</p>
          {:else if use === 'record'}
            <p>{t('Recording on this computer stays off until you turn on the switch in Settings › Recording settings. Then choose which cameras to record in each camera’s Details panel.')}</p>
            <ul class="app-confirm-list">
              <li>{t('Recordings go to a folder you choose. The oldest are deleted when they reach the age you set or when free space runs low; recording pauses if the disk is almost full.')}</li>
              <li>{isWeb ? t('The server records all day and night, with no browser open.') : t('While a camera is recording, this computer is kept from sleeping and the VNVR service keeps running after you close the app.')}</li>
              <li>{t('The recorder keeps recording as before; this is a second copy.')}</li>
            </ul>
          {:else}
            <p>{t('A Hub lets paired phones and computers watch these cameras from anywhere, through an encrypted connection. Cameras stay off the internet. You pair each device on the Hub page and choose what it may see.')}</p>
          {/if}
        </div>
      {/if}
    </div>

    <footer class="app-setup__foot">
      {#if index > 0}
        <button class="vn-btn vn-btn--ghost vn-btn--lg" onclick={() => go(SETUP_STEPS[index - 1])}><ArrowLeft />{t('Back')}</button>
      {/if}
      <span class="app-spacer"></span>
      {#if step === 'devices'}
        <button class="vn-btn vn-btn--lg" class:vn-btn--primary={app.devices.length > 0} onclick={() => go('use')}>{app.devices.length ? t('Next') : t('Add devices later')}</button>
      {:else if step === 'use'}
        <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={finish}>
          {use === 'hub' ? t('Finish and open the Hub page') : use === 'record' ? t('Finish and open recording settings') : t('Finish')}
        </button>
      {:else}
        <button class="vn-btn vn-btn--primary vn-btn--lg" onclick={() => go('devices')}>{t('Next')}</button>
      {/if}
    </footer>
  </div>
</div>
