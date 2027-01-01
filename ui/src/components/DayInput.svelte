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
    /** What it is the day of; "Day" when left out. */
    label?: string;
    /** Shown while no day is picked; the day can then be cleared too. */
    none?: string;
    id?: string;
  }
  let { value, onchange, label, none, id }: Props = $props();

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
  <span aria-hidden="true">{value ? dayLabel(dayStart(value), currentLanguage()) : none}</span>
  <input
    type="date"
    {value}
    max={dateOf(Date.now())}
    {id}
    aria-label={label ?? t('Day')}
    onclick={open}
    onchange={(e) => (e.currentTarget.value || none ? onchange(e.currentTarget.value) : (e.currentTarget.value = value))}
  />
</span>
