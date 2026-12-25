<script lang="ts">
  // Collapsed device column: one compact button per camera (icon and number),
  // numbered across all devices in tree order. Click selects, drag places on a tile.
  import { t } from '../lib/i18n.svelte.ts';
  import { app } from '../lib/app.svelte.ts';
  import { keyOf } from '../lib/wall.ts';
  import { dragChannel } from '../lib/drag.ts';
  import PanelLeftOpen from '@lucide/svelte/icons/panel-left-open';
  import Cctv from '@lucide/svelte/icons/cctv';
  import type { Channel, Device } from '../core/index.ts';

  interface Group {
    device: Device;
    cams: { channel: Channel; key: string; number: number }[];
  }

  const groups = $derived.by(() => {
    let n = 0;
    return app.devices.map<Group>((device) => ({
      device,
      cams: device.channels.map((channel) => ({ channel, key: keyOf(device.id, channel.index), number: ++n })),
    }));
  });

</script>

<nav class="app-strip" aria-label={t('Devices')}>
  <button class="vn-btn vn-btn--ghost vn-btn--icon" aria-label={t('Show devices')} title={t('Show devices')} aria-expanded="false" onclick={() => app.setDevicesCollapsed(false)}>
    <PanelLeftOpen />
  </button>
  <div class="app-strip__list">
    {#each groups as g (g.device.id)}
      <div class="app-strip__group" role="group" aria-label={g.device.name} title={g.device.name}>
        {#each g.cams as cam (cam.key)}
          <button
            class="app-strip__item"
            class:app-strip__item--off={!cam.channel.online}
            aria-current={app.selected === cam.key ? 'true' : undefined}
            title={`#${cam.number} ${cam.channel.name} · ${g.device.name}${cam.channel.online ? '' : ` · ${t('Signal lost')}`}`}
            aria-label={`#${cam.number} ${cam.channel.name}, ${cam.channel.online ? t('Online') : t('Signal lost')}`}
            use:dragChannel={{ key: cam.key, label: cam.channel.name }}
            onclick={() => app.pick(cam.key)}
          >
            <Cctv size={14} />
            <span>#{cam.number}</span>
          </button>
        {/each}
      </div>
    {/each}
  </div>
</nav>
