// Notification providers (Settings → Notifications): pure helpers for the
// provider forms. Which events alert is not here: each camera's alert rules
// decide (camera alerts in its properties, AI alerts on the AI page).

import {
  ErrorCode,
  type BotProviderConfig,
  type BotProviderConfigSet,
  type NotifyConfig,
  type NotifyProviderId,
  type WebhookConfig,
  type WebhookConfigSet,
} from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { t } from './i18n.svelte.ts';
import { unavailableText } from './errors.ts';

export const PROVIDERS: readonly NotifyProviderId[] = ['telegram', 'zalo', 'webhook'];
export type BotProviderId = Exclude<NotifyProviderId, 'webhook'>;

/** Bot token and chat id shapes, as the core checks them. */
export const TOKEN_RE: Record<BotProviderId, RegExp> = {
  telegram: /^[0-9]{3,20}:[A-Za-z0-9_-]{20,100}$/,
  zalo: /^[0-9]{3,20}:[A-Za-z0-9_-]{10,200}$/,
};
export const CHAT_RE: Record<BotProviderId, RegExp> = {
  telegram: /^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})$/,
  zalo: /^[A-Za-z0-9_.-]{1,64}$/,
};
export const MAX_CHATS = 10;
export const MAX_URL = 2048;
export const MIN_SECRET = 8;
export const MAX_SECRET = 256;

/** The providers that are on and fully set up. */
export function readyProviders(c: Pick<NotifyConfig, 'ready'> | null | undefined): NotifyProviderId[] {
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
export function badChatIds(ids: string[], p: BotProviderId = 'telegram'): string[] {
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

/**
 * What a bot provider form (Telegram, Zalo) edits; the token field is empty
 * unless the user types a new one.
 */
export interface BotForm extends QuietForm {
  enabled: boolean;
  token: string;
  chats: string;
}

export function botFormFrom(c: BotProviderConfig): BotForm {
  return { enabled: c.enabled, token: '', chats: c.chatIds.join('\n'), ...quietFrom(c) };
}

/** The notify.config.set body of a bot provider; the token is sent only when a new one was typed. */
export function toBotSet(f: BotForm): BotProviderConfigSet {
  const out: BotProviderConfigSet = { enabled: f.enabled, chatIds: parseChatIds(f.chats), ...quietTo(f) };
  if (f.token.trim()) out.token = f.token.trim();
  return out;
}

/** Problems that stop saving, already translated; empty when the form is fine. */
export function botFormProblems(p: BotProviderId, f: BotForm, hasToken: boolean): string[] {
  const out: string[] = [];
  const token = f.token.trim();
  if (token && !validToken(token, p)) {
    out.push(p === 'telegram' ? t('The bot token does not look right. Copy it again from BotFather.') : t('The bot token does not look right. Copy it again from the Zalo Bot page.'));
  }
  const chats = parseChatIds(f.chats);
  if (badChatIds(chats, p).length) {
    out.push(p === 'telegram' ? t('Chat ids are numbers (groups start with -) or @channelname.') : t('Chat ids are letters, numbers, dots, dashes or underscores.'));
  }
  if (chats.length > MAX_CHATS) out.push(t('At most {count} chats.', { count: MAX_CHATS }));
  if (f.enabled) {
    if (!token && !hasToken) out.push(t('Enter the bot token.'));
    if (!chats.length) out.push(t('Enter at least one chat id.'));
  }
  return out;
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
  const name = p === 'telegram' ? 'Telegram' : p === 'zalo' ? 'Zalo' : t('The webhook');
  switch (err.code) {
    case ErrorCode.DeviceAuth:
      return p === 'webhook' ? t('The webhook refused the request (not authorized). Check the address and the secret.') : t('{name} did not accept the bot token. Copy it again.', { name });
    case ErrorCode.NotFound:
      return p === 'webhook'
        ? t('The webhook address was not found. Check it.')
        : t('{name} cannot find this chat, or the bot may not post there. Send the bot a message first, or add it to the group.', { name });
    case ErrorCode.Unreachable:
      return p === 'webhook' ? t('Cannot reach the webhook address. Check that it is online.') : t('Cannot reach {name}. Check that this computer is online.', { name });
    case ErrorCode.Invalid:
      if (/token/i.test(err.message)) return t('Enter the bot token.');
      if (/chat/i.test(err.message)) return t('Enter at least one chat id.');
      if (/webhook|address/i.test(err.message)) return t('Enter the webhook address.');
      return t('{name} refused the message.', { name });
    case ErrorCode.CoreUnavailable:
      return unavailableText(err);
    default:
      return t(err.message);
  }
}
