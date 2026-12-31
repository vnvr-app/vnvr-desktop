// Notification providers (Settings → Notifications): pure helpers for the
// provider forms. Which events alert is not here: each camera's alert rules
// decide (camera alerts in its properties, AI alerts on the AI page).

import {
  ErrorCode,
  type IdentityProvider,
  type NotifyChat,
  type NotifyConfig,
  type NotifyIdentity,
  type NotifyIdentitySet,
  type NotifyProviderId,
  type WebhookConfig,
  type WebhookConfigSet,
} from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { t } from './i18n.svelte.ts';
import { unavailableText } from './errors.ts';
import { providerName } from './alert-text.ts';

export const IDENTITY_PROVIDERS: readonly IdentityProvider[] = ['telegram', 'zalo', 'zalochat'];
/** Those that take a bot token; Zalo Chat signs in with a QR code. */
export type BotProviderId = Exclude<IdentityProvider, 'zalochat'>;
export const isBot = (p: IdentityProvider): p is BotProviderId => p !== 'zalochat';

/** Bot token and chat id shapes, as the core checks them. */
export const TOKEN_RE: Record<BotProviderId, RegExp> = {
  telegram: /^[0-9]{3,20}:[A-Za-z0-9_-]{20,100}$/,
  zalo: /^[0-9]{3,20}:[A-Za-z0-9_-]{10,200}$/,
};
export const CHAT_RE: Record<IdentityProvider, RegExp> = {
  telegram: /^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$/,
  zalo: /^[A-Za-z0-9_.-]{1,64}$/,
  zalochat: /^(user|group):[0-9]{1,30}$/,
};
export const MAX_CHATS = 10;
export const MAX_URL = 2048;
export const MIN_SECRET = 8;
export const MAX_SECRET = 256;

/** The accounts, and 'webhook', that are on and fully set up. */
export function readyProviders(c: Pick<NotifyConfig, 'ready'> | null | undefined): string[] {
  return c?.ready ?? [];
}

/** At least one provider will carry alerts. */
export function anyProviderReady(c: Pick<NotifyConfig, 'ready'> | null | undefined): boolean {
  return readyProviders(c).length > 0;
}

/** Splits what the user typed into chat ids: commas, spaces or new lines; duplicates dropped. */
export function parseChatIds(text: string): string[] {
  const out: string[] = [];
  for (const id of text.split(/[\s,;]+/)) if (id && !out.includes(id)) out.push(id);
  return out;
}

/** The chat ids that are not valid for the provider, to show under the field. */
export function badChatIds(ids: string[], p: IdentityProvider = 'telegram'): string[] {
  return ids.filter((id) => !CHAT_RE[p].test(id));
}

export function validToken(s: string, p: BotProviderId = 'telegram'): boolean {
  return TOKEN_RE[p].test(s.trim());
}

/** An http(s) address with a host, at most 2048 characters. */
export function validUrl(s: string): boolean {
  const v = s.trim();
  if (!v || v.length > MAX_URL) return false;
  try {
    const u = new URL(v);
    return (u.protocol === 'http:' || u.protocol === 'https:') && !!u.hostname;
  } catch {
    return false;
  }
}

/** Quiet hours, shared by every form. */
interface QuietForm {
  quiet: boolean;
  quietStart: string;
  quietEnd: string;
}

function quietFrom(c: { quietStart?: string; quietEnd?: string }): QuietForm {
  return { quiet: !!(c.quietStart && c.quietEnd), quietStart: c.quietStart || '22:00', quietEnd: c.quietEnd || '06:00' };
}

function quietTo(f: QuietForm): { quietStart?: string; quietEnd?: string } {
  return f.quiet && f.quietStart && f.quietEnd && f.quietStart !== f.quietEnd ? { quietStart: f.quietStart, quietEnd: f.quietEnd } : {};
}

/** What the form of an account edits; the token field is empty unless the user types a new one. */
export interface IdentityForm extends QuietForm {
  name: string;
  enabled: boolean;
  control: boolean;
  token: string;
  chats: NotifyChat[];
}

export function identityFormFrom(i: NotifyIdentity): IdentityForm {
  return { name: i.name, enabled: i.enabled, control: !!i.control, token: '', chats: i.chats.map((c) => ({ ...c })), ...quietFrom(i) };
}

/** The notify.identity.set body; the token is sent only when a new one was typed. */
export function toIdentitySet(id: string, f: IdentityForm): NotifyIdentitySet {
  const token = f.token.trim();
  return {
    id, name: f.name.trim(), enabled: f.enabled,
    chats: f.chats.map((c) => ({ id: c.id, ...(c.name?.trim() ? { name: c.name.trim() } : {}) })),
    ...quietTo(f), ...(f.control ? { control: true } : {}), ...(token ? { token } : {}),
  };
}

/** Why a token cannot be right; '' when it may be. */
export function tokenProblem(p: BotProviderId, token: string): string {
  if (!token.trim()) return t('Enter the bot token.');
  if (validToken(token, p)) return '';
  return p === 'telegram' ? t('The bot token does not look right. Copy it again from BotFather.') : t('The bot token does not look right. Copy it again from the Zalo Bot page.');
}

/** Adds what the user typed to the chats; answers why not, or ''. */
export function addChats(p: IdentityProvider, chats: NotifyChat[], typed: string): string {
  const ids = parseChatIds(typed).filter((id) => !chats.some((c) => c.id === id));
  if (badChatIds(ids, p).length) return p === 'telegram' ? t('Chat ids are numbers (groups start with -) or @channelname.') : t('Chat ids are letters, numbers, dots, dashes or underscores.');
  if (chats.length + ids.length > MAX_CHATS) return t('At most {count} chats.', { count: MAX_CHATS });
  chats.push(...ids.map((id) => ({ id })));
  return '';
}

/** What the webhook form edits; address and secret are empty unless the user types new ones. */
export interface WebhookForm extends QuietForm {
  enabled: boolean;
  url: string;
  secret: string;
}

/**
 * A first token (or webhook address) turns the channel on: someone who sets
 * a channel up wants alerts from it, and a channel left off sends nothing
 * while its test message still arrives. Later saves keep their switch.
 */
export function turnOnAtSetup(f: { enabled: boolean }, typed: string, hadOne: boolean): void {
  if (!hadOne && typed.trim()) f.enabled = true;
}

export function webhookFormFrom(c: WebhookConfig): WebhookForm {
  return { enabled: c.enabled, url: '', secret: '', ...quietFrom(c) };
}

export function toWebhookSet(f: WebhookForm): WebhookConfigSet {
  const out: WebhookConfigSet = { enabled: f.enabled, ...quietTo(f) };
  if (f.url.trim()) out.url = f.url.trim();
  if (f.secret.trim()) out.secret = f.secret.trim();
  return out;
}

export function webhookFormProblems(f: WebhookForm, hasUrl: boolean): string[] {
  const out: string[] = [];
  const url = f.url.trim();
  if (url && !validUrl(url)) out.push(t('The address must start with http:// or https://.'));
  const secret = f.secret.trim();
  if (secret && (secret.length < MIN_SECRET || secret.length > MAX_SECRET)) out.push(t('The secret is {min} to {max} characters.', { min: MIN_SECRET, max: MAX_SECRET }));
  if (f.enabled && !url && !hasUrl) out.push(t('Enter the webhook address.'));
  return out;
}

/** The result of "Send test" in the user's words, by error code. */
export function testErrorText(p: NotifyProviderId, e: unknown): string {
  const err = RpcError.from(e);
  const name = p === 'webhook' ? t('The webhook') : providerName(p);
  switch (err.code) {
    case ErrorCode.DeviceAuth:
      if (p === 'zalochat') return t('Zalo has signed this account out. Sign in again.');
      return p === 'webhook' ? t('The webhook refused the request (not authorized). Check the address and the secret.') : t('{name} did not accept the bot token. Copy it again.', { name });
    case ErrorCode.NotFound:
      return p === 'webhook'
        ? t('The webhook address was not found. Check it.')
        : p === 'zalochat' ? t('Zalo did not find this chat. Choose the chats again.')
        : t('{name} cannot find this chat, or the bot may not post there. Send the bot a message first, or add it to the group.', { name });
    case ErrorCode.Unreachable:
      return p === 'webhook' ? t('Cannot reach the webhook address. Check that it is online.') : t('Cannot reach {name}. Check that this computer is online.', { name });
    case ErrorCode.Invalid:
      if (/token/i.test(err.message)) return t('Enter the bot token.');
      if (/chat/i.test(err.message) && p === 'zalochat') return t('Choose at least one chat.');
      if (/chat/i.test(err.message)) return t('Enter at least one chat id.');
      if (/webhook|address/i.test(err.message)) return t('Enter the webhook address.');
      return t('{name} refused the message.', { name });
    case ErrorCode.CoreUnavailable:
      return unavailableText(err);
    default:
      return t(err.message);
  }
}
