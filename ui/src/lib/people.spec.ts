import { describe, expect, it } from 'vitest';
import { faceSrc, faceWarning, fit, usable } from './people.ts';
import { MockPeople } from '../core/mock/people.ts';
import type { KnownPerson, Passer, PeopleList, PeopleSeen } from '../core/index.ts';

describe('known people', () => {
  it('keeps the shape when shrinking and never enlarges', () => {
    expect(fit(4000, 3000)).toEqual([1600, 1200]);
    expect(fit(300, 200)).toEqual([300, 200]);
  });
  it('tells drawn faces from photos', () => {
    expect(faceSrc(btoa('<svg/>'))).toMatch(/^data:image\/svg/);
    expect(faceSrc('/9j/4AAQ')).toMatch(/^data:image\/jpeg/);
    expect(faceSrc(undefined)).toBe('');
  });
  it('does not count pictures of an older model, and warns about look-alikes first', () => {
    const p = { faces: [{ id: 1, created: '' }, { id: 2, created: '', stale: true }] } as KnownPerson;
    expect(usable(p)).toBe(1);
    expect(faceWarning({ like: 'An', unlike: true }, 'Bình')).toContain('An');
    expect(faceWarning({}, 'Bình')).toBe('');
  });
});

describe('the demo', () => {
  const make = () => {
    const sent: string[] = [];
    const m = new MockPeople({ emit: (n) => sent.push(n.method) });
    m.seedDemo();
    return { m, h: m.handlers, sent };
  };
  const list = (h: MockPeople['handlers']) => h['ai.people.list']({}) as PeopleList;

  it('needs a name nobody has, and consent', () => {
    const { h } = make();
    expect(() => h['ai.people.add']({ name: 'Con gái', agreed: true })).toThrow();
    expect(() => h['ai.people.add']({ name: 'Bà', agreed: false })).toThrow();
    expect((h['ai.people.add']({ name: ' Bà ', agreed: true }) as KnownPerson).name).toBe('Bà');
  });
  it('an answer leaves the list to confirm; learning adds the picture', () => {
    const { h, sent } = make();
    const q = h['ai.people.seen']({ review: true }) as PeopleSeen;
    expect(q.review).toBe(2);
    const s = q.seen[0];
    const before = list(h).people.find((p) => p.id === s.personId)!.faces.length;
    h['ai.people.review']({ id: s.id, right: true, learn: true });
    expect(list(h).people.find((p) => p.id === s.personId)!.faces.length).toBe(before + 1);
    h['ai.people.review']({ id: q.seen[1].id, right: false });
    expect(list(h).review).toBe(0);
    expect(sent).toContain('ai.people.changed');
  });
  it('saying who walked past remembers the face and writes it down', () => {
    const { h } = make();
    const all = () => (h['ai.people.recent']({}) as { recent: Passer[] }).recent;
    const p = list(h).people[1];
    h['ai.people.learn']({ id: all()[0].id, personId: p.id });
    expect(all().length).toBe(2);
    expect(list(h).people[1].faces.length).toBe(p.faces.length + 1);
    // Nothing to learn from when no face was seen.
    expect(() => h['ai.people.learn']({ id: all().find((x) => !x.picture)!.id, personId: p.id })).toThrow();
  });
  it('removing a person removes what was seen of them', () => {
    const { h } = make();
    const p = list(h).people[0];
    h['ai.people.remove']({ id: p.id });
    expect((h['ai.people.seen']({}) as PeopleSeen).seen.some((s) => s.personId === p.id)).toBe(false);
  });
});
