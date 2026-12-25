<script lang="ts" module>
  /** VNVR's card patterns. Each one draws a motif of the product. */
  export const CARD_PATTERNS = ['lens', 'signal', 'wall', 'shield', 'scan', 'nodes', 'wave', 'orbit', 'cloud'] as const;
  export type CardPattern = (typeof CARD_PATTERNS)[number];
</script>

<script lang="ts">
  // Decoration for a feature card (`vn-feature`): soft layered shapes laid
  // over the card's tone, kept to the top right so text stays readable.
  // Colours come from the card's tone (--art-a, --art-b in components.css);
  // the shapes are drawn by VNVR, not taken from anyone's artwork.
  let { pattern = 'orbit', alert = false }: { pattern?: CardPattern; /** shield: an exclamation mark instead of a check */ alert?: boolean } = $props();
  const id = $props.id();
  const a = `${id}-a`;
  const b = `${id}-b`;
  const c = `${id}-c`;
</script>

<svg class="vn-art" viewBox="0 0 400 260" preserveAspectRatio="xMaxYMin meet" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id={a} x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" style="stop-color: var(--art-a); stop-opacity: .95" />
      <stop offset="1" style="stop-color: var(--art-a); stop-opacity: 0" />
    </linearGradient>
    <linearGradient id={b} x1="1" y1="0" x2="0" y2="1">
      <stop offset="0" style="stop-color: var(--art-b); stop-opacity: 1" />
      <stop offset="1" style="stop-color: var(--art-a); stop-opacity: .5" />
    </linearGradient>
    <radialGradient id={c} cx=".5" cy=".5" r=".5">
      <stop offset="0" style="stop-color: #fff; stop-opacity: .35" />
      <stop offset="1" style="stop-color: #fff; stop-opacity: 0" />
    </radialGradient>
  </defs>

  {#if pattern === 'lens'}
    <!-- A camera lens: barrel, rings and an aperture. -->
    <circle cx="330" cy="40" r="170" fill="url(#{a})" opacity=".45" />
    <circle cx="330" cy="40" r="118" fill="none" stroke="#fff" stroke-opacity=".16" stroke-width="26" />
    <circle cx="330" cy="40" r="74" fill="url(#{b})" opacity=".85" />
    <g transform="rotate(14 330 40)" fill="none" stroke="#fff" stroke-opacity=".35" stroke-width="3">
      <polygon points="330,-4 368,18 368,62 330,84 292,62 292,18" />
    </g>
    <circle cx="352" cy="20" r="12" fill="#fff" opacity=".55" />
    <circle cx="190" cy="150" r="9" fill="var(--art-b)" opacity=".9" />
  {:else if pattern === 'signal'}
    <!-- The Hub: one point broadcasting outward. -->
    <circle cx="360" cy="20" r="230" fill="url(#{a})" opacity=".35" />
    {#each [70, 122, 174, 226] as r, i (r)}
      <circle cx="360" cy="20" {r} fill="none" stroke="#fff" stroke-opacity={0.3 - i * 0.06} stroke-width="14" />
    {/each}
    <circle cx="360" cy="20" r="44" fill="url(#{b})" />
    <circle cx="360" cy="20" r="16" fill="#fff" opacity=".7" />
    <circle cx="214" cy="118" r="8" fill="var(--art-b)" />
  {:else if pattern === 'wall'}
    <!-- The live wall: a tilted grid of tiles, one of them live. -->
    <g transform="rotate(-16 300 80)">
      {#each [0, 1, 2] as row (row)}
        {#each [0, 1, 2] as col (col)}
          <rect x={210 + col * 78} y={-50 + row * 78} width="66" height="66" rx="16" fill="#fff" opacity={0.06 + ((row + col) % 3) * 0.05} />
        {/each}
      {/each}
      <rect x="288" y="28" width="66" height="66" rx="16" fill="url(#{b})" />
      <circle cx="340" cy="42" r="6" fill="#fff" opacity=".9" />
    </g>
    <circle cx="380" cy="0" r="150" fill="url(#{c})" />
  {:else if pattern === 'shield'}
    <!-- Security: a shield behind a softer one. -->
    <g transform="rotate(12 320 60)">
      <path d="M320 -70 L430 -30 V60 C430 140 380 190 320 215 C260 190 210 140 210 60 V-30 Z" fill="url(#{a})" opacity=".6" />
      <path d="M320 -20 L392 6 V64 C392 116 360 148 320 164 C280 148 248 116 248 64 V6 Z" fill="url(#{b})" opacity=".9" />
      {#if alert}
        <path d="M320 28 V80" stroke="#fff" stroke-opacity=".8" stroke-width="12" stroke-linecap="round" />
        <circle cx="320" cy="108" r="7" fill="#fff" fill-opacity=".8" />
      {:else}
        <path d="M292 66 L314 88 L352 46" fill="none" stroke="#fff" stroke-opacity=".75" stroke-width="10" stroke-linecap="round" stroke-linejoin="round" />
      {/if}
    </g>
    <circle cx="190" cy="40" r="10" fill="#fff" opacity=".35" />
  {:else if pattern === 'scan'}
    <!-- AI detection: a sweep finding points. -->
    <circle cx="330" cy="50" r="180" fill="url(#{a})" opacity=".4" />
    {#each [60, 110, 160] as r (r)}
      <circle cx="330" cy="50" {r} fill="none" stroke="#fff" stroke-opacity=".16" stroke-width="2" />
    {/each}
    <path d="M330 50 L330 -110 A160 160 0 0 1 468 -30 Z" fill="url(#{b})" opacity=".85" transform="rotate(200 330 50)" />
    <rect x="236" y="74" width="44" height="58" rx="8" fill="none" stroke="#fff" stroke-opacity=".8" stroke-width="3" />
    <circle cx="372" cy="104" r="7" fill="#fff" opacity=".8" />
    <circle cx="300" cy="10" r="5" fill="#fff" opacity=".6" />
  {:else if pattern === 'nodes'}
    <!-- The local network: devices linked to each other. -->
    <circle cx="340" cy="40" r="190" fill="url(#{a})" opacity=".35" />
    <g stroke="#fff" stroke-opacity=".35" stroke-width="3">
      <line x1="230" y1="40" x2="320" y2="90" /><line x1="320" y1="90" x2="380" y2="10" />
      <line x1="320" y1="90" x2="360" y2="170" /><line x1="230" y1="40" x2="290" y2="-20" />
      <line x1="290" y1="-20" x2="380" y2="10" />
    </g>
    <circle cx="320" cy="90" r="30" fill="url(#{b})" />
    <circle cx="230" cy="40" r="13" fill="#fff" opacity=".7" />
    <circle cx="380" cy="10" r="18" fill="#fff" opacity=".45" />
    <circle cx="360" cy="170" r="11" fill="var(--art-b)" />
    <circle cx="290" cy="-20" r="10" fill="#fff" opacity=".5" />
  {:else if pattern === 'wave'}
    <!-- Playback: ribbons running like a timeline. -->
    <path d="M150 -20 C230 40 280 -10 420 60" fill="none" stroke="url(#{a})" stroke-width="46" stroke-linecap="round" opacity=".55" />
    <path d="M190 60 C260 110 320 40 430 120" fill="none" stroke="url(#{b})" stroke-width="34" stroke-linecap="round" />
    <path d="M240 140 C290 170 340 130 430 180" fill="none" stroke="#fff" stroke-opacity=".22" stroke-width="22" stroke-linecap="round" />
    <circle cx="300" cy="74" r="10" fill="#fff" opacity=".85" />
  {:else if pattern === 'cloud'}
    <!-- VNVR Cloud: soft blocks behind drifting clouds, one of them streaming. -->
    {@const cloud = 'M26 62 C11 62 0 51 0 38 C0 25 11 15 25 16 C29 4 42 -4 56 -3 C71 -2 82 9 83 23 C97 22 108 31 108 43 C108 54 99 62 87 62 Z'}
    <circle cx="380" cy="0" r="160" fill="url(#{c})" />
    <rect x="272" y="-86" width="180" height="180" rx="52" fill="url(#{a})" opacity=".5" transform="rotate(22 362 4)" />
    <rect x="206" y="96" width="40" height="40" rx="12" fill="#fff" opacity=".18" transform="rotate(-14 226 116)" />
    <path d={cloud} fill="#fff" opacity=".3" transform="translate(168 18) scale(.56)" />
    <path d={cloud} fill="#fff" opacity=".22" transform="translate(322 118) scale(.68)" />
    <path d={cloud} fill="url(#{b})" transform="translate(246 34) scale(1.24)" />
    <path d="M304 62 L332 78 L304 94 Z" fill="#1d6be0" stroke="#1d6be0" stroke-width="6" stroke-linejoin="round" />
    <circle cx="238" cy="42" r="8" fill="#fff" opacity=".6" />
    <circle cx="142" cy="66" r="5" fill="#fff" opacity=".45" />
    <circle cx="292" cy="150" r="6" fill="#fff" opacity=".55" />
    <circle cx="386" cy="24" r="10" fill="#fff" opacity=".65" />
  {:else}
    <!-- Default: soft rounded blocks with a point of light. -->
    <rect x="230" y="-90" width="230" height="230" rx="60" fill="url(#{a})" opacity=".55" transform="rotate(22 345 25)" />
    <rect x="270" y="20" width="130" height="130" rx="34" fill="url(#{b})" opacity=".9" transform="rotate(-12 335 85)" />
    <circle cx="250" cy="30" r="12" fill="#fff" opacity=".55" />
    <circle cx="380" cy="0" r="140" fill="url(#{c})" />
  {/if}
</svg>
