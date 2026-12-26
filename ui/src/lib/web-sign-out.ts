import { webPost } from '../core/web.ts';

export async function webSignOut(): Promise<void> {
  await webPost('logout', {}).catch(() => undefined);
  location.reload();
}
