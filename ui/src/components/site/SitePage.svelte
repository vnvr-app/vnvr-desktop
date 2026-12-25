<script lang="ts">
  // Installer pages: the same customers → projects → devices as the phone.
  import { t } from '../../lib/i18n.svelte.ts';
  import { site } from '../../lib/site/store.svelte.ts';
  import { siteNav, type SiteTab } from '../../lib/site/nav.svelte.ts';
  import ProjectView from './ProjectView.svelte';
  import CustomersTab from './CustomersTab.svelte';
  import FieldTab from './FieldTab.svelte';
  import CalcTab from './CalcTab.svelte';
  import BulkTab from './BulkTab.svelte';
  import PricesTab from './PricesTab.svelte';
  import BackupTab from './BackupTab.svelte';
  import MyDetails from './MyDetails.svelte';

  const tabs: { id: SiteTab; label: () => string }[] = [
    { id: 'customers', label: () => t('Customers') },
    { id: 'field', label: () => t('Field tools') },
    { id: 'calc', label: () => t('Calculators') },
    { id: 'bulk', label: () => t('Bulk changes') },
    { id: 'prices', label: () => t('Price list') },
    { id: 'details', label: () => t('Your details') },
    { id: 'backup', label: () => t('Backup') },
  ];
  const Views = { customers: CustomersTab, field: FieldTab, calc: CalcTab, bulk: BulkTab, prices: PricesTab, details: MyDetails, backup: BackupTab };
  const View = $derived(Views[siteNav.tab]);

  $effect(() => {
    void site.load();
  });
</script>

<div class="app-scroll">
<div class="app-page">
  {#if site.error}<p role="alert">{t(site.error)}</p>{/if}
  {#if siteNav.projectId}
    <ProjectView projectId={siteNav.projectId} />
  {:else}
    <h1 class="vn-text-title-lg app-page__title">{t('Installer')}</h1>
    <div class="vn-tabs" role="tablist" aria-label={t('Installer')}>
      {#each tabs as tab (tab.id)}
        <button role="tab" aria-selected={siteNav.tab === tab.id} onclick={() => (siteNav.tab = tab.id)}>{tab.label()}</button>
      {/each}
    </div>
    <View />
  {/if}
</div>
</div>
