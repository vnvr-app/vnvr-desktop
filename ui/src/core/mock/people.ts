// Mock of the known people methods (N1): the
// memory, the sightings to confirm and the log. The faces are drawn.
import { ErrorCode, type FaceAddResult, type KnownPerson, type Passer, type PersonActions, type PersonSeen } from '../types.ts';
import { RpcError } from '../client.ts';

const MAX_PEOPLE = 20;
const MAX_FACES = 15;
const DEFAULT_ACTIONS: PersonActions = { notice: false, message: false, picture: true, gapMin: 30 };
const TINTS = ['#e8b796', '#c98f6b', '#f1c9a5', '#a86f4d'];

/** A drawn face, as an SVG in base64 (faceSrc in lib/people.ts tells them apart). */
export function drawFace(seed: number, hair: string): string {
  const skin = TINTS[hair.charCodeAt(1) % TINTS.length];
  const x = 50 + ((seed * 7) % 9) - 4;
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 120"><rect width="100" height="120" fill="#5b6672"/>` +
    `<path d="M10 120c4-26 22-32 40-32s36 6 40 32z" fill="#2f4b66"/><ellipse cx="50" cy="56" rx="26" ry="32" fill="${skin}"/>` +
    `<path d="M22 52c0-30 14-38 28-38s30 8 28 38c-4-16-12-22-28-22s-24 6-28 22z" fill="${hair}"/>` +
    `<circle cx="${x - 10}" cy="56" r="3" fill="#222"/><circle cx="${x + 10}" cy="56" r="3" fill="#222"/>` +
    `<path d="M${x - 8} 74q8 6 16 0" stroke="#8a3b2e" stroke-width="2.5" fill="none"/></svg>`;
  return btoa(svg);
}

interface Deps {
  emit: (n: { method: 'ai.people.changed'; params: Record<string, never> }) => void;
  /** Names of the accounts that can send. */
  ready?: () => string[];
}

const bad = (m: string) => new RpcError(ErrorCode.Invalid, m);
const clean = (s: unknown) => String(s ?? '').trim().replace(/\s+/g, ' ');

export class MockPeople {
  people: (KnownPerson & { hair: string })[] = [];
  seen: PersonSeen[] = [];
  recent: Passer[] = [];
  autoLearnUntil = '';
  now = () => Date.now();
  private seq = 1;

  constructor(private d: Deps) {}

  private person(id: string) {
    const p = this.people.find((x) => x.id === id);
    if (!p) throw new RpcError(ErrorCode.NotFound, 'Not found');
    return p;
  }
  private changed() {
    this.d.emit({ method: 'ai.people.changed', params: {} });
  }
  private name(raw: unknown, not = ''): string {
    const n = clean(raw);
    if (!n || n.length > 40 || this.people.some((p) => p.name === n && p.id !== not)) throw bad('Invalid parameters');
    return n;
  }
  private learn(p: KnownPerson & { hair: string }): FaceAddResult {
    if (p.faces.length >= MAX_FACES) throw bad('The memory is full');
    const face = { id: this.seq++, created: new Date(this.now()).toISOString(), picture: drawFace(this.seq, p.hair) };
    p.faces.push(face);
    return { face };
  }
  private review(): number {
    return this.seen.filter((s) => s.status === 'review').length;
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'ai.people.list': () => ({
      people: this.people.map(({ hair: _, ...p }) => {
        const last = this.seen.find((s) => s.personId === p.id && (s.status === 'sure' || s.status === 'right'));
        return structuredClone({ ...p, ...(last ? { lastSeen: { ...last, picture: undefined } } : {}) });
      }),
      review: this.review(), available: true, maxPeople: MAX_PEOPLE, maxFaces: MAX_FACES, goodFaces: 5,
      ...(this.autoLearnUntil ? { autoLearnUntil: this.autoLearnUntil } : {}),
    }),
    'ai.people.autolearn.set': (p: { hours: number; agreed?: boolean }) => {
      if (p?.hours !== 0 && (!(p?.hours >= 1 && p?.hours <= 72) || p?.agreed !== true)) throw bad('Invalid parameters');
      this.autoLearnUntil = p.hours > 0 ? new Date(this.now() + p.hours * 3600_000).toISOString() : '';
      this.changed();
      return this.handlers['ai.people.list']({});
    },
    'ai.people.add': (p: { name: string; agreed: boolean }) => {
      if (p?.agreed !== true) throw bad('Invalid parameters');
      if (this.people.length >= MAX_PEOPLE) throw bad('The memory is full');
      const x = { id: `p${this.seq++}`, name: this.name(p?.name), created: new Date(this.now()).toISOString(), faces: [], actions: { ...DEFAULT_ACTIONS }, hair: ['#2b211c', '#5a3b26', '#8d8d8d'][this.people.length % 3] };
      this.people.push(x);
      this.changed();
      const { hair: _, ...out } = x;
      return structuredClone(out);
    },
    'ai.people.rename': (p: { id: string; name: string }) => {
      const x = this.person(p?.id);
      x.name = this.name(p.name, x.id);
      for (const s of this.seen) if (s.personId === x.id) s.name = x.name;
      this.changed();
      return {};
    },
    'ai.people.remove': (p: { id: string }) => {
      this.person(p?.id);
      this.people = this.people.filter((x) => x.id !== p.id);
      this.seen = this.seen.filter((x) => x.personId !== p.id);
      this.changed();
      return {};
    },
    'ai.people.face.add': (p: { personId: string; data: string }): FaceAddResult => {
      const x = this.person(p?.personId);
      if (!p.data) throw bad('Invalid picture');
      // The demo: a very small file has no face in it.
      if (p.data.length < 2000) return { reason: 'no_face' };
      const r = this.learn(x);
      this.changed();
      return r;
    },
    'ai.people.face.remove': (p: { id: number }) => {
      const x = this.people.find((q) => q.faces.some((f) => f.id === p?.id));
      if (!x) throw new RpcError(ErrorCode.NotFound, 'Not found');
      x.faces = x.faces.filter((f) => f.id !== p.id);
      this.changed();
      return {};
    },
    'ai.people.seen': (p: { review?: boolean; personId?: string; before?: number; limit?: number }) => ({
      seen: structuredClone(
        this.seen
          .filter((s) => (p?.review ? s.status === 'review' : s.status === 'sure' || s.status === 'right') && (!p?.personId || s.personId === p.personId) && (!p?.before || s.id < p.before))
          .slice(0, p?.limit ?? 40),
      ),
      review: this.review(),
    }),
    'ai.people.actions.set': (p: { id: string; actions: PersonActions }) => {
      if (![10, 30, 60, 240, 720].includes(p?.actions?.gapMin)) throw bad('Invalid parameters');
      this.person(p.id).actions = { ...p.actions };
      this.changed();
      return {};
    },
    'ai.people.actions.test': (p: { id: string }) => {
      this.person(p?.id);
      return { sent: this.d.ready?.() ?? [] };
    },
    'ai.people.recent': () => ({ recent: structuredClone(this.recent), minutes: 30 }),
    'ai.people.learn': (p: { id: number; personId: string }): FaceAddResult => {
      const x = this.recent.find((r) => r.id === p?.id);
      if (!x?.picture) throw new RpcError(ErrorCode.NotFound, 'Not found');
      const who = this.person(p.personId);
      const r = this.learn(who);
      this.seen.unshift({ id: 2000 + this.seq++, personId: who.id, name: who.name, deviceId: x.deviceId, channel: x.channel, at: x.at, last: x.at, status: 'right', score: x.score ?? 0, picture: x.picture });
      this.recent = this.recent.filter((y) => y.id !== x.id);
      this.changed();
      return r;
    },
    'ai.people.review': (p: { id: number; right: boolean; learn?: boolean }): FaceAddResult => {
      const s = this.seen.find((x) => x.id === p?.id);
      if (!s) throw new RpcError(ErrorCode.NotFound, 'Not found');
      const r = p.right && p.learn ? this.learn(this.person(s.personId)) : {};
      s.status = p.right ? 'right' : 'wrong';
      this.changed();
      return r;
    },
  };

  seedDemo(): void {
    const add = (name: string, hair: string, faces: number) => {
      const p = { id: `p${this.seq++}`, name, created: new Date(this.now() - 9 * 864e5).toISOString(), faces: [], actions: { ...DEFAULT_ACTIONS }, hair };
      this.people.push(p);
      for (let i = 0; i < faces; i++) this.learn(p);
      return p;
    };
    const con = add('Con gái', '#2b211c', 7);
    const ong = add('Ông nội', '#8d8d8d', 6);
    add('Anh Tuấn', '#5a3b26', 2);
    const see = (p: typeof con, minsAgo: number, channel: number, status: PersonSeen['status'], score: number) => {
      const at = new Date(this.now() - minsAgo * 60e3).toISOString();
      this.seen.push({ id: 1000 - this.seen.length, personId: p.id, name: p.name, deviceId: 'dwh01', channel, at, last: at, status, score, picture: drawFace(this.seen.length + 3, p.hair) });
    };
    con.actions = { notice: true, message: true, picture: true, gapMin: 30 };
    see(con, 18, 1, 'sure', 0.71);
    see(ong, 47, 2, 'review', 0.45);
    see(ong, 95, 1, 'sure', 0.66);
    see(con, 130, 2, 'review', 0.46);
    see(con, 11 * 60, 1, 'sure', 0.68);
    see(ong, 26 * 60, 1, 'right', 0.47);
    see(con, 27 * 60, 1, 'sure', 0.74);
    const past = (id: number, mins: number, channel: number, x: Partial<Passer>) =>
      this.recent.push({ id, deviceId: 'dwh01', channel, at: new Date(this.now() - mins * 60e3).toISOString(), why: 'nobody', looks: 12, found: 6, ...x });
    past(3, 2, 2, { why: 'near', likeId: con.id, score: 0.36, picture: drawFace(9, '#2b211c') });
    past(2, 6, 1, { why: 'turned', picture: drawFace(5, '#5a3b26') });
    past(1, 11, 2, { why: 'no_face', found: 0 });
  }
}
