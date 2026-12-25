// Where the installer pages are: a tab of the start page, or one project.

export type SiteTab = 'customers' | 'field' | 'calc' | 'bulk' | 'prices' | 'details' | 'backup';
export type ProjectTab = 'devices' | 'plan' | 'check' | 'papers' | 'handover';

export const siteNav = $state({
  tab: 'customers' as SiteTab,
  customerId: null as string | null,
  projectId: null as string | null,
  projectTab: 'devices' as ProjectTab,
});

export function openProject(id: string, tab: ProjectTab = 'devices'): void {
  siteNav.projectId = id;
  siteNav.projectTab = tab;
}
