<script lang="ts">
  // Device configuration for installers: the
  // device's own settings, edited in VNVR. Every save is checked, shown as an
  // old → new list with any warnings, and applied only after the user
  // confirms. An address change is followed until the device answers again.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { toast } from '../lib/toast.svelte.ts';
  import { errorText } from '../lib/errors.ts';
  import Dialog from './Dialog.svelte';
  import {
    checkEncoding,
    checkNetwork,
    checkPorts,
    checkTime,
    checkTitle,
    encodeDiff,
    netDiff,
    passwordProblem,
    portDiff,
    timeDiff,
    zoneLabel,
    ZONES,
    type DiffRow,
  } from '../lib/device-config.ts';
  import type { ConfigCheck, ConfigIssue, ConfigSection, DeviceConfig, EncodeConfig, FollowState, NetConfig, PortConfig, StreamConfig, StreamOptions, TimeConfig } from '../core/index.ts';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import CircleCheck from '@lucide/svelte/icons/circle-check';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import Eye from '@lucide/svelte/icons/eye';
  import EyeOff from '@lucide/svelte/icons/eye-off';

  type Tab = 'general' | 'network' | 'time' | 'video' | 'account' | 'maintenance';

  const target = $derived(app.configTarget);
  const device = $derived(target ? (target.tool ?? app.devices.find((d) => d.id === target.deviceId)) : undefined);
  const open = $derived(!!target && !!device);

  let tab = $state<Tab>('general');
  let channel = $state(1);
  let cfg = $state<DeviceConfig | null>(null);
  let loading = $state(false);
  let loadError = $state('');

  // Drafts: what the user edits, compared with cfg.
  let net = $state<NetConfig | null>(null);
  let ports = $state<PortConfig | null>(null);
  let name = $state('');
  let title = $state('');
  let time = $state<TimeConfig | null>(null);
  let enc = $state<EncodeConfig | null>(null);
  let pw1 = $state('');
  let pw2 = $state('');
  let showPw = $state(false);

  interface Confirm {
    section: ConfigSection | 'password' | 'reboot';
    title: string;
    rows: DiffRow[];
    check?: ConfigCheck;
    values?: unknown;
  }
  let confirm = $state<Confirm | null>(null);
  // Changes that can lock VNVR (and the user) out of the device need a
  // clear warning and a ticked box before the save button works.
  let ack = $state(false);
  $effect(() => {
    void confirm?.section;
    ack = false;
  });
  const needsAck = (s: Confirm['section']) => s === 'password' || s === 'network' || s === 'ports';
  // What can go wrong, for every save: danger (can cut access, needs the
  // ticked box) or warn (visible side effects). Never a silent save.
  function risk(c: Confirm): { level: 'danger' | 'warn'; title: string; lines: string[]; ack: string } | null {
    const dhcp = c.section === 'network' && !!(c.values as { dhcp?: boolean } | undefined)?.dhcp;
    switch (c.section) {
      case 'password':
        return {
          level: 'danger',
          title: t('You can lose access to this device'),
          lines: [
            t('Recorders, phone apps and other software that log in with the old password stop working until you enter the new one there too.'),
            t('Several failed logins with the old password can lock the account for a while.'),
            t('If the new password is lost, only a reset on site brings the device back.'),
          ],
          ack: t('I have written down the new password and know what uses the old one.'),
        };
      case 'network':
        return {
          level: 'danger',
          title: t('The device may become unreachable'),
          lines: [
            dhcp
              ? t('With DHCP the router picks the address. It can change after a restart, and the recorder may lose this camera.')
              : t('If the address, mask or gateway is wrong, neither this computer nor the recorder can reach the device again.'),
            t('Fixing it then needs someone on site, connected to the same network as the device.'),
            t('Port forwarding and other apps that use the old address must be updated by hand.'),
          ],
          ack: t('I have checked the new settings and understand the device may drop off the network.'),
        };
      case 'ports':
        return {
          level: 'danger',
          title: t('Other apps may stop connecting'),
          lines: [
            t('Recorders, phone apps and port forwarding on the router that use the old ports cannot connect until they are changed too.'),
            t('If a port is blocked or already used on the network, the device may become unreachable.'),
          ],
          ack: t('I understand other apps and the router must use the new ports.'),
        };
      case 'name':
        return {
          level: 'warn',
          title: t('The name changes on the device itself'),
          lines: [
            t('The recorder, phone apps and the device’s web page show the new name from now on.'),
            t('A recorder or app that picks cameras by name, and labels or notes kept elsewhere, may no longer match.'),
          ],
          ack: '',
        };
      case 'channelTitle':
        return {
          level: 'warn',
          title: t('The title on the picture changes'),
          lines: [
            t('The new title is written into the video and new recordings. Recordings already made keep the old one.'),
          ],
          ack: '',
        };
      case 'time':
        return {
          level: 'warn',
          title: t('Recordings and events follow the new time'),
          lines: [
            t('A wrong time or time zone puts recordings and events at the wrong hour, so finding them in playback gets hard.'),
            t('If the clock moves back, the device may record over or skip a stretch of video.'),
          ],
          ack: '',
        };
      case 'encoding':
        return {
          level: 'warn',
          title: t('Video restarts with the new settings'),
          lines: [
            t('Live view and recording pause for a few seconds while the stream restarts.'),
            t('A recorder or phone app that cannot play the new settings (for example H.265) may show no picture.'),
            t('Higher resolution or bitrate fills the disk faster and uses more of the network.'),
          ],
          ack: '',
        };
      case 'reboot':
        return {
          level: 'warn',
          title: t('Video and recording stop during the restart'),
          lines: [t('The device is offline for 1 to 2 minutes. Recording on the device stops until it is back.')],
          ack: '',
        };
      default:
        return null;
    }
  }
  let busy = $state(false);
  let saveError = $state('');
  let follow = $state<FollowState | null>(null);

  function draft(c: DeviceConfig) {
    net = c.network ? structuredClone($state.snapshot(c.network)) : null;
    ports = c.ports ? { ...c.ports } : null;
    name = c.name ?? '';
    title = c.channelTitle ?? '';
    time = c.time ? { ...c.time } : null;
    enc = c.encoding ? structuredClone($state.snapshot(c.encoding)) : null;
  }

  async function load(sections?: ConfigSection[]) {
    if (!target || !app.core) return;
    loading = true;
    loadError = '';
    try {
      const c = await app.core.deviceConfig(target.deviceId, channel, sections);
      if (sections && cfg) {
        cfg = { ...cfg, ...c, caps: cfg.caps };
      } else {
        cfg = c;
      }
      draft(cfg);
      if (!tabList.includes(tab)) tab = tabList[0] ?? 'maintenance';
    } catch (e) {
      loadError = errorText(e);
    } finally {
      loading = false;
    }
  }

  // Open: start on the asked channel, read everything.
  let openedFor = '';
  $effect(() => {
    const k = target ? `${target.deviceId}:${target.channel ?? ''}` : '';
    if (k === openedFor) return;
    openedFor = k;
    if (!target) return;
    channel = target.tool ? 0 : (target.channel ?? device?.channels[0]?.index ?? 1);
    tab = target.tab ?? (target.channel ? 'video' : 'general');
    cfg = null;
    confirm = null;
    saveError = '';
    pw1 = pw2 = '';
    void load();
  });

  // A device that moves, or restarts, is followed by the core.
  $effect(() => {
    if (!app.core || !target) return;
    const id = target.deviceId;
    return app.core.onDeviceFollow((f) => {
      if (f.deviceId !== id) return;
      follow = f;
      if (f.state === 'back') {
        toast(f.reason === 'reboot' ? t('The device is back after the restart.') : t('VNVR reaches the device at {host}.', { host: hostPort(f.host, f.port) }));
        void load();
      } else if (f.state === 'unchanged') {
        void load();
      }
    });
  });

  function close() {
    // A Tools login is only for this dialog: drop it in the core.
    if (target?.tool && app.core) void app.core.toolsClose(target.deviceId).catch(() => undefined);
    app.configTarget = null;
    follow = null;
  }

  const caps = $derived(cfg?.caps);
  const tabList = $derived.by<Tab[]>(() => {
    if (!caps) return [];
    const out: Tab[] = [];
    if (caps.name || caps.channelTitle) out.push('general');
    if (caps.network || caps.ports) out.push('network');
    if (caps.time) out.push('time');
    if (caps.encoding) out.push('video');
    if (caps.password) out.push('account');
    out.push('maintenance');
    return out;
  });
  const tabLabel: Record<Tab, string> = {
    general: 'General',
    network: 'Network',
    time: 'Time',
    video: 'Video',
    account: 'Account',
    maintenance: 'Maintenance',
  };

  function onTabKey(e: KeyboardEvent) {
    const i = tabList.indexOf(tab);
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault();
      tab = tabList[(i + (e.key === 'ArrowRight' ? 1 : tabList.length - 1)) % tabList.length];
      document.getElementById(`cfg-tab-${tab}`)?.focus();
    }
  }

  const hostPort = (h: string, p: number) => (p && p !== 80 ? `${h}:${p}` : h);
  const others = $derived(app.devices.filter((d) => d.id !== target?.deviceId).map((d) => d.host));

  // Inline checks as the user types.
  const netCheck = $derived(cfg?.network && net ? checkNetwork(cfg.network, net, others) : null);
  const portCheck = $derived(cfg?.ports && ports ? checkPorts(cfg.ports, ports) : null);
  const timeCheck = $derived(time ? checkTime(time) : null);
  const encCheck = $derived(cfg?.encoding && enc ? checkEncoding(enc, cfg.encoding) : null);
  const nameCheck = $derived(checkTitle('name', name));
  const titleCheck = $derived(checkTitle('channelTitle', title));
  const pwProblem = $derived(pw1 ? passwordProblem(pw1, '') : '');

  const issue = (c: ConfigCheck | null, field: string): string => {
    const i = c?.errors.find((x) => x.field === field);
    return i ? t(i.message, i.params) : '';
  };
  const warnText = (i: ConfigIssue) => t(i.message, i.params);

  const netRows = $derived(cfg?.network && net ? netDiff(cfg.network, net) : []);
  const portRows = $derived(cfg?.ports && ports ? portDiff(cfg.ports, ports) : []);
  const timeRows = $derived(cfg?.time && time ? timeDiff(cfg.time, time) : []);
  const encRows = $derived(cfg?.encoding && enc ? encodeDiff(cfg.encoding, enc) : []);

  // Save: ask the core to check, then show what changes.
  async function review(section: ConfigSection, label: string, rows: DiffRow[], values: unknown) {
    if (!target || !app.core) return;
    busy = true;
    saveError = '';
    try {
      const check = await app.core.checkDeviceConfig({ deviceId: target.deviceId, channel, section, values });
      confirm = { section, title: t('Confirm: {what}', { what: label }), rows, check, values };
    } catch (e) {
      saveError = errorText(e);
    } finally {
      busy = false;
    }
  }

  async function apply() {
    if (!confirm || !target || !app.core) return;
    const c = confirm;
    busy = true;
    saveError = '';
    try {
      if (c.section === 'password') {
        await app.core.changeDevicePassword(target.deviceId, pw1);
        pw1 = pw2 = '';
        toast(target.tool ? t('Password changed on the device. Write it down: VNVR does not keep it for devices not added.') : t('Password changed. VNVR now logs in with the new one.'));
      } else if (c.section === 'reboot') {
        follow = await app.core.rebootDevice(target.deviceId);
      } else {
        const r = await app.core.setDeviceConfig({ deviceId: target.deviceId, channel, section: c.section, values: c.values, force: true });
        if (!r.applied) {
          confirm = { ...c, check: r.check };
          return;
        }
        if (r.follow) follow = r.follow;
        if (r.config) {
          cfg = { ...cfg!, ...r.config, caps: cfg!.caps, errors: cfg!.errors };
          draft(cfg);
        }
        toast(t('Saved on the device.'));
      }
      confirm = null;
    } catch (e) {
      saveError = errorText(e);
    } finally {
      busy = false;
    }
  }

  function revert(section: ConfigSection) {
    if (!cfg) return;
    if (section === 'network' && cfg.network) net = structuredClone($state.snapshot(cfg.network));
    if (section === 'ports' && cfg.ports) ports = { ...cfg.ports };
    if (section === 'time' && cfg.time) time = { ...cfg.time };
    if (section === 'encoding' && cfg.encoding) enc = structuredClone($state.snapshot(cfg.encoding));
    if (section === 'name') name = cfg.name ?? '';
    if (section === 'channelTitle') title = cfg.channelTitle ?? '';
  }

  // Channel picker for Video and the channel title.
  async function pickChannel(ch: number) {
    channel = ch;
    await load(['channelTitle', 'encoding']);
  }

  const resLabel = (w: number, h: number) => {
    const p = h >= 2160 ? '4K' : h >= 1440 ? '2K' : h >= 1080 ? '1080p' : h >= 720 ? '720p' : h >= 480 && w >= 704 ? 'D1' : h >= 480 ? 'VGA' : h >= 360 ? '360p' : 'CIF';
    return `${w}×${h} (${p})`;
  };
  function resolutions(s: StreamConfig, o?: StreamOptions) {
    const list = o?.resolutions?.length ? [...o.resolutions] : [];
    if (!list.some((r) => r.w === s.width && r.h === s.height)) list.unshift({ w: s.width, h: s.height });
    return list;
  }
  const setRes = (s: StreamConfig, v: string) => {
    const [w, h] = v.split('x').map(Number);
    s.width = w;
    s.height = h;
  };

  const followText = $derived.by(() => {
    const f = follow;
    if (!f) return '';
    if (f.state === 'waiting')
      return f.reason === 'reboot' ? t('The device is restarting. This takes 1 to 2 minutes.') : t('Waiting for the device at {host}…', { host: f.host ? hostPort(f.host, f.port) : t('its new address') });
    if (f.state === 'back') return f.reason === 'reboot' ? t('The device is back after the restart.') : t('VNVR reaches the device at {host}.', { host: hostPort(f.host, f.port) });
    if (f.state === 'unchanged') return t('The device kept its old address {host}. It may have refused the change.', { host: hostPort(f.host, f.port) });
    return f.reason === 'reboot'
      ? t('The device did not come back within 3 minutes. Check its power and cable.')
      : t('VNVR cannot reach the device at {host}. Put this computer on the same network (for example give it an address in that subnet), or check the cable.', { host: hostPort(f.host, f.port) });
  });
  const waiting = $derived(follow?.state === 'waiting');
</script>

{#snippet warnings(c: ConfigCheck | undefined | null)}
  {#if c?.warnings.length}
    <div class="vn-banner vn-banner--warn" role="status">
      <TriangleAlert />
      <div class="vn-col">{#each c.warnings as w (w.field + w.message)}<span>{warnText(w)}</span>{/each}</div>
    </div>
  {/if}
{/snippet}

{#snippet saveBar(section: ConfigSection, label: string, rows: DiffRow[], values: unknown, check: ConfigCheck | null)}
  <div class="app-actions app-cfg__save">
    <span class="app-spacer app-cfg__changes">{rows.length ? t('{count, plural, one {# change} other {# changes}}', { count: rows.length }) : t('No changes')}</span>
    <button class="vn-btn vn-btn--ghost" disabled={!rows.length || busy} onclick={() => revert(section)}><RotateCcw />{t('Undo')}</button>
    <button class="vn-btn vn-btn--primary" disabled={!rows.length || busy || waiting || (check ? !check.ok : false)} onclick={() => review(section, label, rows, values)}>{t('Review and save')}</button>
  </div>
{/snippet}

{#snippet stream(label: string, s: StreamConfig, o: StreamOptions | undefined, prefix: 'main' | 'sub')}
  <fieldset class="vn-card app-cfg__stream">
    <legend class="vn-card__title">{label}</legend>
    <div class="vn-grid">
      <div class="vn-field" class:vn-field--error={issue(encCheck, `${prefix}.codec`)}>
        <label for="cfg-{prefix}-codec">{t('Codec')}</label>
        <select id="cfg-{prefix}-codec" class="vn-input" bind:value={s.codec}>
          {#each o?.codecs?.length ? o.codecs : [s.codec] as c (c)}<option value={c}>{c.toUpperCase().replace('H26', 'H.26')}</option>{/each}
        </select>
        <span class="vn-field__help">{issue(encCheck, `${prefix}.codec`)}</span>
      </div>
      <div class="vn-field" class:vn-field--error={issue(encCheck, `${prefix}.resolution`)}>
        <label for="cfg-{prefix}-res">{t('Resolution')}</label>
        <select id="cfg-{prefix}-res" class="vn-input" value={`${s.width}x${s.height}`} onchange={(e) => setRes(s, e.currentTarget.value)}>
          {#each resolutions(s, o) as r (r.w + 'x' + r.h)}<option value={`${r.w}x${r.h}`}>{resLabel(r.w, r.h)}</option>{/each}
        </select>
        <span class="vn-field__help">{issue(encCheck, `${prefix}.resolution`)}</span>
      </div>
      <div class="vn-field" class:vn-field--error={issue(encCheck, `${prefix}.fps`)}>
        <label for="cfg-{prefix}-fps">{t('Frame rate (fps)')}</label>
        <input id="cfg-{prefix}-fps" class="vn-input" type="number" min="1" max={o?.maxFps || 120} bind:value={s.fps} />
        <span class="vn-field__help">{issue(encCheck, `${prefix}.fps`) || (o?.maxFps ? t('Up to {max}', { max: o.maxFps }) : '')}</span>
      </div>
      <div class="vn-field" class:vn-field--error={issue(encCheck, `${prefix}.bitrate`)}>
        <label for="cfg-{prefix}-br">{t('Bitrate (Kbps)')}</label>
        <input id="cfg-{prefix}-br" class="vn-input" type="number" min={o?.minKbps || 16} max={o?.maxKbps || 65536} step="64" bind:value={s.bitrateKbps} />
        <span class="vn-field__help">{issue(encCheck, `${prefix}.bitrate`) || (o?.maxKbps ? `${o.minKbps ?? 16}–${o.maxKbps}` : '')}</span>
      </div>
      {#if s.bitrateMode}
        <div class="vn-field">
          <span class="vn-field__label" id="cfg-{prefix}-mode">{t('Bitrate control')}</span>
          <div class="vn-seg" role="group" aria-labelledby="cfg-{prefix}-mode">
            <button aria-pressed={s.bitrateMode === 'cbr'} onclick={() => (s.bitrateMode = 'cbr')} title={t('Constant: the same bitrate all the time')}>CBR</button>
            <button aria-pressed={s.bitrateMode === 'vbr'} onclick={() => (s.bitrateMode = 'vbr')} title={t('Variable: up to the bitrate, less when little moves')}>VBR</button>
          </div>
        </div>
      {/if}
      <div class="vn-field" class:vn-field--error={issue(encCheck, `${prefix}.gop`)}>
        <label for="cfg-{prefix}-gop">{t('I-frame interval')}</label>
        <input id="cfg-{prefix}-gop" class="vn-input" type="number" min="1" max={o?.maxGop || 1000} bind:value={s.gop} />
        <span class="vn-field__help">{issue(encCheck, `${prefix}.gop`) || t('Frames; about twice the frame rate.')}</span>
      </div>
    </div>
  </fieldset>
{/snippet}

<Dialog open={open} title={device ? t('Configure {name}', { name: device.name }) : ''} onclose={close}>
  {#snippet tabs()}
    {#if cfg}
      <div class="vn-tabs" role="tablist" aria-label={t('Device settings')}>
        {#each tabList as k (k)}
          <button id="cfg-tab-{k}" role="tab" aria-selected={tab === k} aria-controls="cfg-panel" tabindex={tab === k ? 0 : -1} onclick={() => (tab = k)} onkeydown={onTabKey}>{t(tabLabel[k])}</button>
        {/each}
      </div>
    {/if}
  {/snippet}

  {#if device}
    <div class="vn-col app-cfg">
      <div class="app-cfg__meta">
        <span class="vn-mono">{hostPort(device.host, device.port)}</span>
        {#if device.info.model}<span>· {device.info.model}</span>{/if}
        {#if device.info.firmware}<span>· {device.info.firmware}</span>{/if}
        {#if cfg?.network?.mac}<span>· <span class="vn-mono">{cfg.network.mac}</span></span>{/if}
      </div>

      {#if follow}
        <div class="vn-banner" class:vn-banner--warn={follow.state === 'unchanged' || follow.state === 'lost'} role="status" aria-live="polite">
          {#if waiting}<LoaderCircle class="app-spin" />{:else if follow.state === 'back'}<CircleCheck />{:else}<TriangleAlert />{/if}
          <div>{followText}</div>
        </div>
      {/if}

      {#if loading && !cfg}
        <p class="app-cfg__loading"><LoaderCircle class="app-spin" />{t('Reading settings from the device…')}</p>
      {:else if loadError}
        <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{loadError}</div></div>
        <div><button class="vn-btn" onclick={() => load()}>{t('Try again')}</button></div>
      {:else if cfg}
        {#if saveError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{saveError}</div></div>{/if}

          <div id="cfg-panel" role="tabpanel" aria-labelledby="cfg-tab-{tab}" class="vn-col">
            {#if tab === 'general'}
              {#if caps?.name}
                <div class="vn-card vn-col">
                  <div class="vn-field" class:vn-field--error={!nameCheck.ok}>
                    <label for="cfg-name">{t('Device name')}</label>
                    <input id="cfg-name" class="vn-input" bind:value={name} maxlength="32" />
                    <span class="vn-field__help">{issue(nameCheck, 'name') || (target?.tool ? t('Shown in the device menus and other apps.') : t('Shown in the device menus and other apps. The name in VNVR is set in the device properties.'))}</span>
                  </div>
                  {@render saveBar('name', t('Device name'), name.trim() !== (cfg.name ?? '') ? [{ label: 'Device name', from: cfg.name ?? '', to: name.trim() }] : [], name, nameCheck)}
                </div>
              {/if}
              {#if caps?.channelTitle}
                <div class="vn-card vn-col">
                  {@render channelPicker()}
                  <div class="vn-field" class:vn-field--error={!titleCheck.ok}>
                    <label for="cfg-title">{t('Channel title')}</label>
                    <input id="cfg-title" class="vn-input" bind:value={title} maxlength="32" />
                    <span class="vn-field__help">{issue(titleCheck, 'channelTitle') || t('Shown on the picture and in the recorder. VNVR uses it as the camera name.')}</span>
                  </div>
                  {@render saveBar('channelTitle', t('Channel title'), title.trim() !== (cfg.channelTitle ?? '') ? [{ label: 'Channel title', from: cfg.channelTitle ?? '', to: title.trim() }] : [], title, titleCheck)}
                </div>
              {/if}
            {:else if tab === 'network'}
              {#if net && cfg.network}
                <div class="vn-card vn-col">
                  <div class="vn-card__title">{t('IP address')}</div>
                  <label class="vn-switch">
                    <input type="checkbox" bind:checked={net.dhcp} />
                    <span class="vn-switch__track"></span>
                    <span>{t('Get the address from the router (DHCP)')}</span>
                  </label>
                  <div class="vn-grid">
                    {#each [['address', 'IP address', '192.168.1.64'], ['mask', 'Subnet mask', '255.255.255.0'], ['gateway', 'Gateway', '192.168.1.1']] as [k, label, ph] (k)}
                      <div class="vn-field" class:vn-field--error={issue(netCheck, k)}>
                        <label for="cfg-{k}">{t(label)}</label>
                        <input id="cfg-{k}" class="vn-input vn-input--mono" inputmode="decimal" placeholder={ph} disabled={net.dhcp} bind:value={net[k as 'address' | 'mask' | 'gateway']} />
                        <span class="vn-field__help">{issue(netCheck, k)}</span>
                      </div>
                    {/each}
                    {#each [['dns1', 'Primary DNS', '8.8.8.8'], ['dns2', 'Secondary DNS', '1.1.1.1']] as [k, label, ph] (k)}
                      <div class="vn-field" class:vn-field--error={issue(netCheck, k)}>
                        <label for="cfg-{k}">{t(label)}</label>
                        <input id="cfg-{k}" class="vn-input vn-input--mono" inputmode="decimal" placeholder={ph} bind:value={net[k as 'dns1' | 'dns2']} />
                        <span class="vn-field__help">{issue(netCheck, k)}</span>
                      </div>
                    {/each}
                  </div>
                  <div class="app-actions app-cfg__quick">
                    <span>{t('Quick DNS')}:</span>
                    <button class="vn-btn vn-btn--ghost" onclick={() => net && ((net.dns1 = '8.8.8.8'), (net.dns2 = '8.8.4.4'))}>Google</button>
                    <button class="vn-btn vn-btn--ghost" onclick={() => net && ((net.dns1 = '1.1.1.1'), (net.dns2 = '1.0.0.1'))}>Cloudflare</button>
                    <button class="vn-btn vn-btn--ghost" onclick={() => net && ((net.dns1 = net.gateway), (net.dns2 = ''))}>{t('Same as gateway')}</button>
                  </div>
                  {@render warnings(netCheck)}
                  {@render saveBar('network', t('Network'), netRows, net, netCheck)}
                </div>
              {:else if cfg.errors?.network}
                <div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{t(cfg.errors.network)}</div></div>
              {/if}
              {#if ports && cfg.ports}
                <div class="vn-card vn-col">
                  <div class="vn-card__title">{t('Ports')}</div>
                  <div class="vn-grid">
                    {#each [['http', 'HTTP'], ['https', 'HTTPS'], ['rtsp', 'RTSP'], ['sdk', 'SDK']] as [k, label] (k)}
                      {#if cfg.ports[k as keyof PortConfig]}
                        <div class="vn-field" class:vn-field--error={issue(portCheck, k)}>
                          <label for="cfg-port-{k}">{label}</label>
                          <input id="cfg-port-{k}" class="vn-input vn-input--mono" type="number" min="1" max="65535" bind:value={ports[k as keyof PortConfig]} />
                          <span class="vn-field__help">{issue(portCheck, k)}</span>
                        </div>
                      {/if}
                    {/each}
                  </div>
                  {@render warnings(portCheck)}
                  {@render saveBar('ports', t('Ports'), portRows, ports, portCheck)}
                </div>
              {/if}
            {:else if tab === 'time' && time && cfg.time}
              <div class="vn-card vn-col">
                <label class="vn-switch">
                  <input type="checkbox" bind:checked={time.ntpEnabled} />
                  <span class="vn-switch__track"></span>
                  <span>{t('Sync with a time server (NTP)')}</span>
                </label>
                <div class="vn-grid">
                  <div class="vn-field" class:vn-field--error={issue(timeCheck, 'ntpServer')}>
                    <label for="cfg-ntp">{t('Time server')}</label>
                    <input id="cfg-ntp" class="vn-input vn-input--mono" list="cfg-ntp-list" disabled={!time.ntpEnabled} bind:value={time.ntpServer} />
                    <datalist id="cfg-ntp-list"><option value="pool.ntp.org"></option><option value="vn.pool.ntp.org"></option><option value="time.google.com"></option><option value="time.windows.com"></option></datalist>
                    <span class="vn-field__help">{issue(timeCheck, 'ntpServer')}</span>
                  </div>
                  {#if cfg.time.ntpIntervalMin}
                    <div class="vn-field" class:vn-field--error={issue(timeCheck, 'ntpIntervalMin')}>
                      <label for="cfg-ntp-int">{t('Sync every (minutes)')}</label>
                      <input id="cfg-ntp-int" class="vn-input" type="number" min="1" max="10080" disabled={!time.ntpEnabled} bind:value={time.ntpIntervalMin} />
                      <span class="vn-field__help">{issue(timeCheck, 'ntpIntervalMin')}</span>
                    </div>
                  {/if}
                  {#if time.hasOffset}
                    <div class="vn-field">
                      <label for="cfg-zone">{t('Time zone')}</label>
                      <select id="cfg-zone" class="vn-input" bind:value={time.offsetSec}>
                        {#each ZONES.includes(time.offsetSec) ? ZONES : [time.offsetSec, ...ZONES] as z (z)}<option value={z}>{zoneLabel(z)}{z === 7 * 3600 ? ` · ${t('Vietnam')}` : ''}</option>{/each}
                      </select>
                    </div>
                  {/if}
                </div>
                {#if time.hasDst}
                  <label class="vn-switch">
                    <input type="checkbox" bind:checked={time.dst} />
                    <span class="vn-switch__track"></span>
                    <span>{t('Daylight saving time')}</span>
                  </label>
                {/if}
                <p class="app-cfg__note">{t('To set the clock to this computer now, use Sync time in the site checklist.')}</p>
                {@render saveBar('time', t('Time'), timeRows, time, timeCheck)}
              </div>
            {:else if tab === 'video' && enc && cfg.encoding}
              {@render channelPicker()}
              {@render stream(t('HD stream (main)'), enc.main, cfg.encoding.mainOptions, 'main')}
              {@render stream(t('SD stream (sub)'), enc.sub, cfg.encoding.subOptions, 'sub')}
              {@render warnings(encCheck)}
              {@render saveBar('encoding', t('Video'), encRows, enc, encCheck)}
            {:else if tab === 'account'}
              <div class="vn-card vn-col">
                <div class="vn-card__title">{t('Change the device password')}</div>
                <p class="app-cfg__note">{t('Changes the password of the account VNVR logs in with. VNVR stores the new one once the device accepts it. Other apps that use this account need the new password too.')}</p>
                <div class="vn-grid">
                  <div class="vn-field" class:vn-field--error={!!pwProblem}>
                    <label for="cfg-pw1">{t('New password')}</label>
                    <input id="cfg-pw1" class="vn-input" type={showPw ? 'text' : 'password'} autocomplete="new-password" bind:value={pw1} />
                  </div>
                  <div class="vn-field" class:vn-field--error={!!pw2 && pw2 !== pw1}>
                    <label for="cfg-pw2">{t('Repeat the new password')}</label>
                    <input id="cfg-pw2" class="vn-input" type={showPw ? 'text' : 'password'} autocomplete="new-password" bind:value={pw2} />
                  </div>
                </div>
                <!-- One line under both fields: the rule, or what is wrong. -->
                <p class="app-cfg__pwhelp" class:app-cfg__pwhelp--error={!!pwProblem || (!!pw2 && pw2 !== pw1)} aria-live="polite">
                  {pwProblem ? t(pwProblem) : pw2 && pw2 !== pw1 ? t('The passwords do not match.') : t('8 to 32 characters, with at least two of: lower case, upper case, digits, symbols.')}
                </p>
                <div class="app-actions">
                  <button class="vn-btn vn-btn--ghost" onclick={() => (showPw = !showPw)}>{#if showPw}<EyeOff />{t('Hide')}{:else}<Eye />{t('Show')}{/if}</button>
                  <span class="app-spacer"></span>
                  <button class="vn-btn vn-btn--primary" disabled={!pw1 || !!pwProblem || pw1 !== pw2 || busy || waiting} onclick={() => (confirm = { section: 'password', title: t('Change the device password'), rows: [] })}>{t('Change password')}</button>
                </div>
              </div>
            {:else if tab === 'maintenance'}
              <div class="vn-card vn-col">
                <div class="vn-card__title">{t('Restart the device')}</div>
                <p class="app-cfg__note">{t('Video and recording on the device stop for 1 to 2 minutes. VNVR reconnects on its own.')}</p>
                <div class="app-actions">
                  <span class="app-spacer"></span>
                  <button class="vn-btn vn-btn--danger" disabled={!caps?.reboot || busy || waiting} onclick={() => (confirm = { section: 'reboot', title: t('Restart {name}?', { name: device.name }), rows: [] })}>{t('Restart')}</button>
                </div>
              </div>
              <div class="vn-card vn-col">
                <div class="vn-card__title">{t('Factory reset')}</div>
                <p class="app-cfg__note">{t('VNVR does not reset devices: a reset erases the password and network settings and often makes the device unreachable. Use the reset button on the device, or its own web page, while you are on site.')}</p>
              </div>
            {/if}
          </div>
      {/if}
    </div>
  {/if}
</Dialog>

<!-- Every save asks here first (CONTRIBUTING.md: important actions always
     warn): what changes on which device, old → new, and what can go wrong. -->
<Dialog open={!!confirm && !!device} title={confirm?.title ?? ''} onclose={() => !busy && (confirm = null)}>
  {#if confirm && device}
    {@const r = risk(confirm)}
    <div class="vn-col app-cfg__confirm">
      <dl class="app-cfg__target">
        <div class="vn-kv"><dt>{t('Device')}</dt><dd>{device.name}{device.info.model && device.info.model !== device.name ? ` · ${device.info.model}` : ''}</dd></div>
        <div class="vn-kv"><dt>{t('Address')}</dt><dd class="vn-mono">{hostPort(device.host, device.port)}</dd></div>
        {#if cfg?.network?.mac}<div class="vn-kv"><dt>MAC</dt><dd class="vn-mono">{cfg.network.mac}</dd></div>{/if}
        {#if target?.tool}<div class="vn-kv"><dt>{t('In VNVR')}</dt><dd>{t('No, opened from Tools')}</dd></div>{/if}
      </dl>
      {#if confirm.rows.length}
        <table class="app-cfg__diff">
          <thead><tr><th>{t('Setting')}</th><th>{t('Now')}</th><th>{t('After saving')}</th></tr></thead>
          <tbody>
            {#each confirm.rows as row (row.label)}
              <tr><td>{t(row.label)}</td><td class="vn-mono">{row.from === 'On' || row.from === 'Off' ? t(row.from) : row.from || '—'}</td><td class="vn-mono"><b>{row.to === 'On' || row.to === 'Off' ? t(row.to) : row.to || '—'}</b></td></tr>
            {/each}
          </tbody>
        </table>
      {/if}
      {#if confirm.check && !confirm.check.ok}
        <div class="vn-banner vn-banner--danger" role="alert">
          <TriangleAlert /><div class="vn-col">{#each confirm.check.errors as e (e.field + e.message)}<span>{warnText(e)}</span>{/each}</div>
        </div>
      {/if}
      {@render warnings(confirm.check)}
      {#if r}
        <div class="vn-banner {r.level === 'danger' ? 'vn-banner--danger' : 'vn-banner--warn'}" role="alert">
          <TriangleAlert />
          <div class="vn-col app-cfg__risk"><b>{r.title}</b>{#each r.lines as l (l)}<span>{l}</span>{/each}</div>
        </div>
      {/if}
      {#if confirm.section === 'network' || confirm.section === 'ports'}
        <p class="app-cfg__note">{t('The device may drop the connection for a moment. VNVR then looks for it at the new address and updates it everywhere.')}</p>
      {/if}
      {#if saveError}<div class="vn-banner vn-banner--danger" role="alert"><TriangleAlert /><div>{saveError}</div></div>{/if}
      {#if needsAck(confirm.section)}
        <label class="app-cfg__ack"><input type="checkbox" bind:checked={ack} disabled={busy} />{r?.ack}</label>
      {/if}
    </div>
  {/if}
  {#snippet footer()}
    {#if confirm}
      <button class="vn-btn vn-btn--ghost" disabled={busy} onclick={() => (confirm = null)}>{t('Back')}</button>
      <button class="vn-btn" class:vn-btn--danger={confirm.section === 'reboot' || needsAck(confirm.section)} class:vn-btn--primary={confirm.section !== 'reboot' && !needsAck(confirm.section)} disabled={busy || (confirm.check ? !confirm.check.ok : false) || (needsAck(confirm.section) && !ack)} onclick={apply}>
        {#if busy}<LoaderCircle class="app-spin" />{/if}
        {confirm.section === 'reboot' ? t('Restart now') : confirm.section === 'password' ? t('Change the password') : confirm.check?.warnings.length ? t('Save anyway') : t('Save on the device')}
      </button>
    {/if}
  {/snippet}
</Dialog>

{#snippet channelPicker()}
  {#if device && device.channels.length > 1}
    <div class="vn-field app-cfg__channel">
      <label for="cfg-channel">{t('Channel')}</label>
      <select id="cfg-channel" class="vn-input" value={channel} disabled={loading} onchange={(e) => void pickChannel(Number(e.currentTarget.value))}>
        {#each device.channels as c (c.index)}<option value={c.index}>{String(c.index).padStart(2, '0')} · {c.name}</option>{/each}
      </select>
    </div>
  {/if}
{/snippet}
