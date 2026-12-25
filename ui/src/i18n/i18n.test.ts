// Run: node --test --experimental-strip-types ui/src/i18n/i18n.test.ts
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { t, setCatalogForTest, setLocale, missingKeys } from './index.ts';

test('English is the key and the fallback', () => {
  setCatalogForTest('en', {});
  assert.equal(t('Add device'), 'Add device');
  assert.equal(missingKeys.size, 0);
});

test('translates and records missing keys', () => {
  setCatalogForTest('vi', { 'Add device': 'Thêm thiết bị' });
  assert.equal(t('Add device'), 'Thêm thiết bị');
  assert.equal(t('Signal lost'), 'Signal lost');
  assert.ok(missingKeys.has('Signal lost'));
});

test('named variables', () => {
  setCatalogForTest('vi', { 'Viewing {count} cameras': 'Đang xem {count} camera' });
  assert.equal(t('Viewing {count} cameras', { count: 4 }), 'Đang xem 4 camera');
  assert.equal(t('Hello {name}'), 'Hello {name}');
});

test('plural in English, with exact match', () => {
  setCatalogForTest('en', {});
  const k = '{count, plural, =0 {No cameras} one {# camera} other {# cameras}}';
  assert.equal(t(k, { count: 0 }), 'No cameras');
  assert.equal(t(k, { count: 1 }), '1 camera');
  assert.equal(t(k, { count: 1200 }), '1,200 cameras');
});

test('plural translated to a language with one form', () => {
  const k = '{count, plural, one {# camera} other {# cameras}}';
  setCatalogForTest('vi', { [k]: '{count, plural, other {# camera}}' });
  assert.equal(t(k, { count: 1 }), '1 camera');
  assert.equal(t(k, { count: 3 }), '3 camera');
});

test('select and nesting', () => {
  setCatalogForTest('en', {});
  const k = '{path, select, p2p {Direct ({ms} ms)} relay {Via relay ({ms} ms)} other {Local}}';
  assert.equal(t(k, { path: 'relay', ms: 130 }), 'Via relay (130 ms)');
  assert.equal(t(k, { path: 'lan' }), 'Local');
});

test('context keys', () => {
  setCatalogForTest('vi', { 'Record|verb': 'Ghi hình', 'Record|noun': 'Bản ghi' });
  assert.equal(t('Record', { context: 'verb' }), 'Ghi hình');
  assert.equal(t('Record', { context: 'noun' }), 'Bản ghi');
  setCatalogForTest('en', {});
  assert.equal(t('Record', { context: 'verb' }), 'Record');
});

test('later sources override earlier ones and broken sources are ignored', async () => {
  await setLocale('vi', [
    async () => ({ 'Add device': 'Thêm thiết bị', Cancel: 'Hủy' }),
    async () => { throw new Error('bad file'); },
    async () => ({ Cancel: 'Hủy bỏ' }),
  ]);
  assert.equal(t('Add device'), 'Thêm thiết bị');
  assert.equal(t('Cancel'), 'Hủy bỏ');
  await setLocale('en');
  assert.equal(t('Cancel'), 'Cancel');
});

test('unbalanced braces do not throw', () => {
  setCatalogForTest('en', {});
  assert.equal(t('Broken {count'), 'Broken {count');
});

test('empty placeholder values fall back to English', () => {
  setCatalogForTest('vi', { 'Export clip': '' });
  assert.equal(t('Export clip'), 'Export clip');
  assert.ok(missingKeys.has('Export clip'));
});
