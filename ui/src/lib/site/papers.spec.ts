import { describe, expect, it } from 'vitest';
import { acceptanceHtml, quoteHtml, type PaperText } from '../installer-shared/papers/html.ts';
import { strokePath } from '../installer-shared/papers/model.ts';
import { cleanAcceptance, cleanQuote, cleanSignature, fitSignature, sealPaper, SETTING_MAX } from './papers.ts';

const x: PaperText = { t: (k) => k, locale: 'en', date: () => 'today' };
const bad = '<img src=x onerror=alert(1)>';

describe('saved papers', () => {
  it('keeps nothing hostile in a quote read back from the store', () => {
    const q = cleanQuote({ customer: { name: bad }, lines: [{ name: bad, price: bad, qty: bad }], note: bad });
    const html = quoteHtml(q, 0, x);
    expect(html).not.toContain('<img');
  });

  it('keeps nothing hostile in an acceptance record', () => {
    const a = cleanAcceptance({
      devices: [{ name: bad, channels: bad }],
      customerSign: [bad, 'M1 2L3 4'],
      plan: { floors: [{ name: bad, walls: [[bad, 0, 1, 1]], cams: [{ x: bad, range: bad, lens: bad }] }] },
    });
    expect(a.customerSign).toEqual(['M1 2L3 4']);
    expect(acceptanceHtml(a, x)).not.toContain('<img');
  });

  it('forbids scripts and loading in the finished file', () => {
    const html = sealPaper(quoteHtml(cleanQuote({}), 0, x), 'Press <Ctrl+P>');
    expect(html).toContain("default-src 'none'; style-src 'unsafe-inline'");
    expect(html).toContain('Press &lt;Ctrl+P&gt;');
  });
});

describe('signature', () => {
  it('accepts what strokePath draws, a dot included', () => {
    const s = [strokePath([[1, 1]]), strokePath([[1, 1], [9, 9], [20, 5]])];
    expect(cleanSignature(s)).toEqual(s);
  });

  it('is thinned until it fits in a setting', () => {
    const long = Array.from({ length: 10 }, (_, k) => strokePath(Array.from({ length: 400 }, (_, i) => [i, (i * 7 + k) % 300] as [number, number])));
    const fit = fitSignature(long);
    expect(JSON.stringify(fit).length).toBeLessThanOrEqual(SETTING_MAX);
    expect(fit).toHaveLength(10);
    expect(cleanSignature(fit)).toEqual(fit);
  });
});
