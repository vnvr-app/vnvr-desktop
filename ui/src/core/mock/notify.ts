// Mock of the notification providers (notify.*): Telegram, Zalo Bot and a
// webhook. Secrets stay here; the UI only ever sees them masked.
//
// Demo rules for "Send test": a token whose secret starts with "bad" is
// refused, chat "404" does not exist, "@offline" (or a webhook host
// "offline.test") stands for no network. Linking: a token whose secret
// starts with "hook" is attached to a webhook until removeWebhook; the
// demo user "sends" the code LINK_DEMO_MS after it is shown.

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type BotProviderConfig,
  type BotProviderConfigSet,
  type BotInfo,
  type NotifyConfig,
  type NotifyConfigSet,
  type NotifyLinkState,
  type NotifyProviderId,
  type WebhookConfig,
  type WebhookConfigSet,
} from '../types.ts';
import { CHAT_RE, MAX_CHATS, MAX_SECRET, MIN_SECRET, TOKEN_RE, validUrl, type BotProviderId } from '../../lib/notify.ts';

type Quiet = { quietStart?: string; quietEnd?: string };
interface Bot extends Quiet {
  enabled: boolean;
  token: string;
  chatIds: string[];
}
interface Hook extends Quiet {
  enabled: boolean;
  url: string;
  secret: string;
}

/** How long the demo waits before "sending" the link code. */
export const LINK_DEMO_MS = 5000;
const LINK_TTL_MS = 10 * 60_000;
const DEMO_CHAT: Record<BotProviderId, { id: string; name: string }> = {
  telegram: { id: '-1001234567890', name: 'Gia đình' },
  zalo: { id: '6ede9afa66b88fe6d6a9', name: 'Nhóm bảo vệ' },
};

const CLOCK = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;
const invalid = () => new RpcError(ErrorCode.Invalid, 'Invalid notification settings');
const NAMES: Record<NotifyProviderId, string> = { telegram: 'Telegram', zalo: 'Zalo', webhook: 'Webhook' };

/** Whether t's clock time is in [start, end); the range may wrap past midnight. */
export function inQuiet(start: string | undefined, end: string | undefined, now: Date): boolean {
  if (!start || !end || start === end) return false;
  const cur = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
  return start < end ? cur >= start && cur < end : cur >= start || cur < end;
}

function checkQuiet(c: Quiet): Quiet {
  if (!!c.quietStart !== !!c.quietEnd || (c.quietStart && (!CLOCK.test(c.quietStart) || !CLOCK.test(c.quietEnd!)))) throw invalid();
  return c.quietStart ? { quietStart: c.quietStart, quietEnd: c.quietEnd } : {};
}

export class MockNotify {
  private bots: Record<BotProviderId, Bot> = {
    telegram: { enabled: false, token: '', chatIds: [] },
    zalo: { enabled: false, token: '', chatIds: [] },
  };
  private hook: Hook = { enabled: false, url: '', secret: '' };
  private links: Partial<Record<BotProviderId, NotifyLinkState & { token: string; at: number }>> = {};
  private webhookRemoved = new Set<string>();
  /** The clock; tests may replace it. */
  now = () => Date.now();
  readonly handlers: Record<string, (p: any) => unknown>;

  constructor() {
    this.handlers = {
      'notify.config.get': () => this.config(),
      'notify.config.set': (p: NotifyConfigSet) => {
        if (!p || typeof p !== 'object') throw invalid();
        // Check everything before changing anything, like the core.
        const next = {
          telegram: p.telegram ? this.botNext('telegram', p.telegram) : this.bots.telegram,
          zalo: p.zalo ? this.botNext('zalo', p.zalo) : this.bots.zalo,
        };
        const hook = p.webhook ? this.hookNext(p.webhook) : this.hook;
        this.bots = next;
        this.hook = hook;
        return this.config();
      },
      'notify.test': (p: { provider?: NotifyProviderId }) => this.test(p?.provider ?? 'telegram'),
      'notify.verify': (p: { provider: BotProviderId; token?: string }) => this.verify(this.botId(p), this.tokenOf(p)),
      'notify.link.start': (p: { provider: BotProviderId; token?: string; removeWebhook?: boolean }) => this.startLink(this.botId(p), this.tokenOf(p), !!p.removeWebhook),
      'notify.link.status': (p: { provider: BotProviderId }) => this.linkStatus(this.botId(p)),
      'notify.link.cancel': (p: { provider: BotProviderId }) => {
        const l = this.links[this.botId(p)];
        if (l?.state === 'waiting') Object.assign(l, { state: 'stopped', code: undefined });
        return {};
      },
    };
  }

  /** The providers that are on and fully set up. */
  ready(): NotifyProviderId[] {
    const out: NotifyProviderId[] = [];
    for (const id of ['telegram', 'zalo'] as const) {
      const b = this.bots[id];
      if (b.enabled && b.token && b.chatIds.length) out.push(id);
    }
    if (this.hook.enabled && this.hook.url) out.push('webhook');
    return out;
  }

  /** Every ready provider is in its quiet hours (nothing would go out now). */
  allQuiet(now: Date): boolean {
    const ready = this.ready();
    return ready.length > 0 && ready.every((id) => inQuiet(this.quietOf(id).quietStart, this.quietOf(id).quietEnd, now));
  }

  private quietOf(id: NotifyProviderId): Quiet {
    return id === 'webhook' ? this.hook : this.bots[id];
  }

  private config(): NotifyConfig {
    return { telegram: this.botView('telegram'), zalo: this.botView('zalo'), webhook: this.hookView(), ready: this.ready() };
  }

  private botView(id: BotProviderId): BotProviderConfig {
    const b = this.bots[id];
    const [bot, secret = ''] = b.token.split(':');
    return {
      enabled: b.enabled,
      chatIds: [...b.chatIds],
      hasToken: !!b.token,
      ...(b.token ? { tokenMasked: `${bot}:••••${secret.slice(-4)}` } : {}),
      ...(b.quietStart ? { quietStart: b.quietStart, quietEnd: b.quietEnd } : {}),
    };
  }

  private hookView(): WebhookConfig {
    const h = this.hook;
    let masked = '';
    try {
      if (h.url) masked = `${new URL(h.url).origin}/…`;
    } catch {
      /* stored only after validation */
    }
    return {
      enabled: h.enabled,
      hasUrl: !!h.url,
      hasSecret: !!h.secret,
      ...(masked ? { urlMasked: masked } : {}),
      ...(h.quietStart ? { quietStart: h.quietStart, quietEnd: h.quietEnd } : {}),
    };
  }

  private botNext(id: BotProviderId, c: BotProviderConfigSet): Bot {
    if (!Array.isArray(c.chatIds) || c.chatIds.length > MAX_CHATS || c.chatIds.some((x) => !CHAT_RE[id].test(x))) throw invalid();
    const token = c.token?.trim();
    if (token && !TOKEN_RE[id].test(token)) throw invalid();
    return {
      enabled: !!c.enabled,
      token: c.token !== undefined ? (token ?? '') : this.bots[id].token,
      chatIds: [...new Set(c.chatIds)],
      ...checkQuiet(c),
    };
  }

  private hookNext(c: WebhookConfigSet): Hook {
    const url = c.url?.trim();
    const secret = c.secret?.trim();
    if (url && !validUrl(url)) throw invalid();
    if (secret && (secret.length < MIN_SECRET || secret.length > MAX_SECRET)) throw invalid();
    return {
      enabled: !!c.enabled,
      url: c.url !== undefined ? (url ?? '') : this.hook.url,
      secret: c.secret !== undefined ? (secret ?? '') : this.hook.secret,
      ...checkQuiet(c),
    };
  }

  private test(id: NotifyProviderId): { sent: number } {
    const name = NAMES[id];
    if (id === 'webhook') {
      if (!this.hook.url) throw new RpcError(ErrorCode.Invalid, 'No webhook address saved');
      if (new URL(this.hook.url).hostname === 'offline.test') throw new RpcError(ErrorCode.Unreachable, 'Cannot reach the webhook');
      return { sent: 1 };
    }
    const b = this.bots[id];
    if (!b.token) throw new RpcError(ErrorCode.Invalid, 'No bot token saved');
    if (!b.chatIds.length) throw new RpcError(ErrorCode.Invalid, 'No chat id saved');
    if (b.token.split(':')[1].startsWith('bad')) throw new RpcError(ErrorCode.DeviceAuth, `${name} did not accept the bot token`);
    if (b.chatIds.includes('@offline')) throw new RpcError(ErrorCode.Unreachable, `Cannot reach ${name}`);
    if (b.chatIds.includes('404')) throw new RpcError(ErrorCode.NotFound, `${name} chat not found, or the bot cannot post there`);
    return { sent: b.chatIds.length };
  }

  private botId(p: { provider?: string } | undefined): BotProviderId {
    if (p?.provider !== 'telegram' && p?.provider !== 'zalo') throw new RpcError(ErrorCode.Invalid, 'Unknown notification provider');
    return p.provider;
  }

  private tokenOf(p: { provider: BotProviderId; token?: string }): string {
    const typed = p.token?.trim();
    if (typed) {
      if (!TOKEN_RE[p.provider].test(typed)) throw invalid();
      return typed;
    }
    const saved = this.bots[p.provider].token;
    if (!saved) throw new RpcError(ErrorCode.Invalid, 'No bot token saved');
    return saved;
  }

  private verify(id: BotProviderId, token: string): BotInfo {
    if (token.split(':')[1].startsWith('bad')) throw new RpcError(ErrorCode.DeviceAuth, `${NAMES[id]} did not accept the bot token`);
    return id === 'zalo' ? { botId: '1459232241454765289', botName: 'Bot Camera Nhà' } : { botId: '4242', botName: 'VNVR Camera (@vnvr_camera_bot)' };
  }

  private startLink(id: BotProviderId, token: string, removeWebhook: boolean): NotifyLinkState {
    const info = this.verify(id, token);
    if (removeWebhook) this.webhookRemoved.add(token);
    if (token.split(':')[1].startsWith('hook') && !this.webhookRemoved.has(token)) throw new RpcError(ErrorCode.Unsupported, 'The bot is attached to a webhook');
    const code = String(Math.floor(Math.random() * 1_000_000)).padStart(6, '0');
    const at = this.now();
    this.links[id] = { provider: id, state: 'waiting', code, expiresAt: new Date(at + LINK_TTL_MS).toISOString(), botName: info.botName, token, at };
    return this.linkStatus(id);
  }

  private linkStatus(id: BotProviderId): NotifyLinkState {
    const l = this.links[id];
    if (!l) return { provider: id, state: '' };
    if (l.state === 'waiting' && this.now() - l.at >= LINK_DEMO_MS) {
      // The demo user sent the code: save the token and the chat, switch on.
      const b = this.bots[id];
      const chat = DEMO_CHAT[id];
      this.bots[id] = { ...b, enabled: true, token: l.token, chatIds: b.chatIds.includes(chat.id) ? b.chatIds : [...b.chatIds, chat.id].slice(0, MAX_CHATS) };
      Object.assign(l, { state: 'linked', code: undefined, chatId: chat.id, chatName: chat.name });
    } else if (l.state === 'waiting' && this.now() - l.at >= LINK_TTL_MS) {
      Object.assign(l, { state: 'expired', code: undefined });
    }
    const { token: _t, at: _a, ...out } = l;
    return { ...out };
  }
}
