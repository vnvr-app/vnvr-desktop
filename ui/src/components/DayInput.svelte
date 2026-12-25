<script lang="ts">
  // The day of a playback or event list. The system draws a date field in
  // its own region's order, whatever language the app is in, so the day is
  // written here and the field itself lies unseen on top: a click or
  // Space/Enter opens its calendar, the arrow keys still change it.
  import { t, currentLanguage } from '../lib/i18n.svelte.ts';
  import { dateOf, dayStart } from '../lib/timeline.ts';
  import { dayLabel } from '../lib/dates.ts';

  interface Props {
    value: string;
    onchange: (day: string) => void;
  }
  let { value, onchange }: Props = $props();

  function open(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    try {
      el.showPicker?.();
    } catch {
      // Already open, or not allowed here: the field still takes the keys.
    }
  }
</script>

<span class="app-pb__date">
  <span aria-hidden="true">{dayLabel(dayStart(value), currentLanguage())}</span>
  <input
    type="date"
    {value}
    max={dateOf(Date.now())}
    aria-label={t('Day')}
    onclick={open}
    onchange={(e) => (e.currentTarget.value ? onchange(e.currentTarget.value) : (e.currentTarget.value = value))}
  />
</span>
