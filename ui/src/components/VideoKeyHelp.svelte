<script lang="ts">
  // Where the stream encryption password is found, by the kind of device.
  import { t } from '../lib/i18n.svelte.ts';
  import type { Vendor } from '../core/index.ts';

  let { vendor }: { vendor?: Vendor | '' } = $props();
</script>

{#if vendor === 'hikvision'}
  {t('On the recorder: System › Network › Advanced › Platform Access, next to Enable Stream Encryption. It is often called the verification code. Menu names differ between versions.')}
{:else}
  {t('It is set where the encryption was turned on: in the menu of the device, or in the app of its brand. It is often called the verification code or encryption password.')}
{/if}
