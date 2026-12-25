import { describe, expect, it } from 'vitest';
import { RpcError } from '../core/client.ts';
import { ErrorCode, type TelegramConfig, type WebhookConfig } from '../core/types.ts';
import {
  anyProviderReady, badChatIds, botFormFrom, botFormProblems, parseChatIds, readyProviders, testErrorText, toBotSet, toWebhookSet,
  turnOnAtSetup, validToken, validUrl, webhookFormFrom, webhookFormProblems,
} from './notify.ts';

const cfg: TelegramConfig = {
  enabled: true,
  hasToken: true,
  tokenMasked: '123456789:••••abcd',
  chatIds: ['1001', '@my_channel'],
  quietStart: '22:00',
  quietEnd: '06:00',
};

describe('bot provider form', () => {
  it('splits and checks chat ids per provider', () => {
    expect(parseChatIds(' 1001, -1002003004005\n@my_channel 1001 ')).toEqual(['1001', '-1002003004005', '@my_channel']);
    expect(badChatIds(['1001', 'abc', '@ab', '@good_name'])).toEqual(['abc', '@ab']);
    expect(badChatIds(['abc', 'u.42', 'no space'], 'zalo')).toEqual(['no space']);
  });

  it('checks the shape of a bot token', () => {
    expect(validToken('123456789:AAFakeTokenForTests_abcdefghijk')).toBe(true);
    expect(validToken('123456789')).toBe(false);
    expect(validToken('abc:AAFakeTokenForTests_abcdefghijk')).toBe(false);
    expect(validToken('123456:short', 'telegram')).toBe(false);
    expect(validToken('123456:abcdefghij', 'zalo')).toBe(true);
  });

  it('round-trips a config and sends the token only when a new one is typed', () => {
    const f = botFormFrom(cfg);
    expect(f.token).toBe('');
    expect(f.quiet).toBe(true);
    const set = toBotSet(f);
    expect(set).not.toHaveProperty('token');
    expect(set).toEqual({ enabled: true, chatIds: ['1001', '@my_channel'], quietStart: '22:00', quietEnd: '06:00' });
    f.token = ' 123456789:AAFakeTokenForTests_abcdefghijk ';
    f.quiet = false;
    const set2 = toBotSet(f);
    expect(set2.token).toBe('123456789:AAFakeTokenForTests_abcdefghijk');
    expect(set2).not.toHaveProperty('quietStart');
  });

  it('lists what stops saving', () => {
    const f = botFormFrom(cfg);
    expect(botFormProblems('telegram', f, true)).toEqual([]);
    f.chats = '';
    expect(botFormProblems('telegram', f, false)).toHaveLength(2);
    f.enabled = false;
    expect(botFormProblems('telegram', f, false)).toEqual([]);
    f.token = 'nope';
    f.chats = 'x';
    expect(botFormProblems('telegram', f, false)).toHaveLength(2);
    expect(botFormProblems('zalo', f, false)).toHaveLength(1);
  });

  it('explains test failures by code, with the provider name', () => {
    expect(testErrorText('telegram', new RpcError(ErrorCode.DeviceAuth, 'x'))).toContain('bot token');
    expect(testErrorText('zalo', new RpcError(ErrorCode.NotFound, 'x'))).toContain('Zalo');
    expect(testErrorText('telegram', new RpcError(ErrorCode.Unreachable, 'x'))).toContain('Telegram');
    expect(testErrorText('telegram', new RpcError(ErrorCode.Invalid, 'No chat id saved'))).toBe('Enter at least one chat id.');
    expect(testErrorText('webhook', new RpcError(ErrorCode.Invalid, 'No webhook address saved'))).toBe('Enter the webhook address.');
    expect(testErrorText('webhook', new RpcError(ErrorCode.Unreachable, 'x'))).toContain('webhook');
  });
});

describe('webhook form', () => {
  const hook: WebhookConfig = { enabled: false, hasUrl: true, urlMasked: 'https://h.test/…', hasSecret: false };
  it('checks the address and the secret', () => {
    expect(validUrl('https://h.test/x')).toBe(true);
    expect(validUrl('ftp://h.test')).toBe(false);
    expect(validUrl('not a url')).toBe(false);
    const f = webhookFormFrom(hook);
    expect(webhookFormProblems(f, true)).toEqual([]);
    f.enabled = true;
    expect(webhookFormProblems(f, false)).toEqual(['Enter the webhook address.']);
    f.url = 'nope';
    f.secret = 'short';
    expect(webhookFormProblems(f, true)).toHaveLength(2);
  });
  it('sends address and secret only when typed', () => {
    const f = webhookFormFrom(hook);
    expect(toWebhookSet(f)).toEqual({ enabled: false });
    f.url = ' https://h.test/new ';
    f.secret = 'longenough';
    expect(toWebhookSet(f)).toEqual({ enabled: false, url: 'https://h.test/new', secret: 'longenough' });
  });
});

describe('ready providers', () => {
  it('tells whether anything will carry alerts', () => {
    expect(anyProviderReady(null)).toBe(false);
    expect(anyProviderReady({ ready: [] })).toBe(false);
    expect(readyProviders({ ready: ['zalo'] })).toEqual(['zalo']);
    expect(anyProviderReady({ ready: ['webhook'] })).toBe(true);
  });
});

describe('turnOnAtSetup', () => {
  it('turns a channel on when its first token is saved', () => {
    const f = { enabled: false };
    turnOnAtSetup(f, '  ', false);
    expect(f.enabled).toBe(false);
    turnOnAtSetup(f, '123:abc', true);
    expect(f.enabled).toBe(false); // a later token keeps the switch
    turnOnAtSetup(f, '123:abc', false);
    expect(f.enabled).toBe(true);
  });
});
