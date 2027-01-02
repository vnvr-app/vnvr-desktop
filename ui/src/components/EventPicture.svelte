<script lang="ts">
  // The picture of an event, loaded when it scrolls into view.
  import Activity from '@lucide/svelte/icons/activity';
  import VideoOff from '@lucide/svelte/icons/video-off';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import type { DeviceEvent } from '../core/index.ts';
  import { app } from '../lib/app.svelte.ts';
  import { eventPicture } from '../lib/event-pictures.ts';

  let { event, size = 'sm' }: { event: DeviceEvent; size?: 'sm' | 'md' } = $props();
  let el = $state<HTMLElement | undefined>();
  let url = $state<string | null>(null);
  let visible = $state(false);

  $effect(() => {
    if (!el) return;
    const io = new IntersectionObserver((es) => {
      if (es.some((x) => x.isIntersecting)) {
        visible = true;
        io.disconnect();
      }
    });
    io.observe(el);
    return () => io.disconnect();
  });

  $effect(() => {
    const id = event.id;
    if (!visible || !event.snapshot || !app.core) return;
    let live = true;
    void eventPicture(app.core, id).then((u) => {
      if (live) url = u;
    });
    return () => {
      live = false;
    };
  });
</script>

<span class="app-evpic app-evpic--{size}" class:app-evpic--none={!event.snapshot} bind:this={el}>
  {#if url}<img data-zoom src={url} alt="" />{:else if event.snapshot}<!-- still loading -->{:else if event.kind === 'videoloss'}<VideoOff />{:else if event.kind === 'motion'}<Activity />{:else}<ImageOff />{/if}
</span>
