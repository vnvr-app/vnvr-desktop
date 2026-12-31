// Scenarios to start from. Cameras, services and chats are left to the user.
import type { Component } from 'svelte';
import type { Flow } from '../../core/types.ts';
import { t } from '../i18n.svelte.ts';
import { build, emptyFlow, newId, type Tree } from './graph.ts';
import { defaultsOf } from './blocks.ts';
import Armchair from '@lucide/svelte/icons/armchair';
import Moon from '@lucide/svelte/icons/moon';
import School from '@lucide/svelte/icons/school';
import Smartphone from '@lucide/svelte/icons/smartphone';
import Car from '@lucide/svelte/icons/car';
import Bike from '@lucide/svelte/icons/bike';
import Flame from '@lucide/svelte/icons/flame';
import Dog from '@lucide/svelte/icons/dog';
import HeartPulse from '@lucide/svelte/icons/heart-pulse';
import ShieldCheck from '@lucide/svelte/icons/shield-check';
import Workflow from '@lucide/svelte/icons/workflow';

export const FLOW_ICONS: Record<string, Component<any>> = { moon: Moon, school: School, phone: Smartphone, car: Car, bike: Bike, flame: Flame, dog: Dog, fall: HeartPulse, seat: Armchair, shield: ShieldCheck, workflow: Workflow };
export const flowIcon = (f: Pick<Flow, 'icon'>) => FLOW_ICONS[f.icon ?? ''] ?? Workflow;

export interface Template {
  id: string;
  icon: string;
  name: string;
  who: string;
  /** What to weigh when two samples do the same. */
  note?: string;
  make: () => Flow;
}
const END: Tree = ['end'];
// Tokens stay as they are: they are filled in when the scenario runs.
const K = { camera: '{camera}', time: '{time}', answer: '{answer}', plate: '{plate}' };

const fallen = (): Tree => ['ask', { question: t('Is somebody lying on the floor, or fallen and unable to get up? Resting on a bed or sofa does not count.') }, {
  yes: ['once', { gap: 600 }, { yes: [['notice', { text: t('Somebody may have fallen at {camera}, {time}. Please check now.', K), loud: true }, END], ['zalo', { text: t('Somebody may have fallen at {camera}, {time}. {answer}', K), retry: 2 }, END]], no: END }],
  no: END,
  unsure: ['notice', { text: t('The AI is not sure, look at {camera}', K) }, END],
}];
/** The rule “lying” of the camera looks first and the AI provider is asked when it suspects a fall; the clock asks now and then for what it misses. */
function fallFiltered(): Flow {
  const f = build(t('Somebody has fallen, filtered here'), 'fall', { rest: 0 }, ['behave', { rule: 'lying' }, ['once', { gap: 60 }, { yes: ['snap', {}, fallen()], no: END }]], defaultsOf);
  const clock = { id: newId(), type: 'clock' as const, x: 0, y: 0, cfg: { ...defaultsOf('clock'), every: 600 } };
  f.nodes.push(clock);
  f.edges.push({ id: newId(), from: f.nodes[0]!.id, port: 'out', to: clock.id }, { id: newId(), from: clock.id, port: 'yes', to: f.nodes.find((n) => n.type === 'snap')!.id });
  return f;
}

export function templates(): Template[] {
  const T = (id: string, icon: string, name: string, who: string, start: Parameters<typeof build>[2], tree: Tree): Template => ({ id, icon, name, who, make: () => build(name, icon, start, tree, defaultsOf) });
  return [
    T('stranger', 'moon', t('Stranger at night'), t('Homes'), { from: '22:00', to: '06:00' },
      ['see', { class: 'person', hold: 3 }, ['face', {}, {
        known: END,
        stranger: ['snap', { object: true }, ['ask', { question: t('Is this person climbing the gate, forcing a lock or peering into the house?') }, {
          yes: [['speak', { text: t('This area has cameras. The owner has been told.') }, END], ['zalo', { text: t('A stranger at {camera}, {time}. {answer}', K) }, END]],
          no: END,
          unsure: ['notice', { text: t('Please look at {camera}, {time}', K) }, END],
        }]],
        unsure: ['notice', { text: t('Somebody at {camera}, face not clear', K) }, END],
      }]]),
    T('class', 'school', t('Classroom: remind when copying'), t('Schools'), { from: '07:00', to: '11:30', rest: 300 },
      ['clock', { every: 60 }, ['snap', {}, ['ask', { question: t('Is a pupil in the picture looking at notes or at another pupil’s work?') }, {
        yes: ['speak', { text: t('Please, everyone, keep to your own work.') }, ['zalo', { text: t('{camera}, {time}: maybe copying, please check the picture. {answer}', K) }, END]],
        no: END,
        unsure: ['mark', { label: t('For the teacher to check') }, END],
      }]]]),
    T('phone', 'phone', t('Phone during working hours'), t('Shops and offices'), { from: '08:00', to: '17:30', rest: 1800 },
      ['behave', { rule: 'using_phone' }, ['snap', {}, [['tele', { text: t('Phone in use at {camera}, {time}', K) }, END], ['mark', { label: t('Using a phone') }, END]]]]),
    T('car', 'car', t('Unknown vehicle at the gate'), t('Companies and apartment blocks'), { rest: 0, busy: 'both' },
      ['plate', {}, ['list', {}, { yes: END, no: ['snap', {}, ['zalo', { text: t('Unknown vehicle {plate} at {camera}, {time}', K) }, END]] }]]),
    T('fire', 'flame', t('Smoke or fire'), t('Warehouses and kitchens'), { rest: 0 },
      ['clock', { every: 60 }, ['snap', {}, ['ask', { question: t('Is there smoke or an open fire?') }, {
        yes: [['speak', { text: t('Possible fire. Please check now.'), volume: 100 }, END], ['once', { gap: 300 }, { yes: ['tele', { text: t('Possible fire at {camera}! {answer}', K), retry: 2 }, END], no: END }]],
        no: END,
        unsure: ['notice', { text: t('The AI is not sure, look at {camera}', K), loud: true }, END],
      }]]]),
    T('pet', 'dog', t('Dog on the sofa'), t('Homes'), { rest: 300 },
      ['see', { class: 'dog', hold: 3 }, ['speak', { text: t('Get down!') }, ['mark', { label: t('Dog on the sofa') }, END]]]),
    // The provider sees every picture: the surest way, and the one that sends most.
    { ...T('fall', 'fall', t('Somebody has fallen'), t('Homes with elderly people, stairs, workshops'), { rest: 0 }, ['clock', { every: 60 }, ['snap', {}, fallen()]]),
      note: t('Asks the AI provider every minute: about 1,440 pictures a day for each camera.') },
    { id: 'fall-filter', icon: 'fall', name: t('Somebody has fallen, filtered here'), who: t('To compare: fewer pictures sent, may miss more'), make: fallFiltered,
      note: t('Asks only when this computer sees somebody lying down, and every 10 minutes: from about 144 pictures a day for each camera.') },
    T('bike', 'bike', t('Watch over a parked motorbike'), t('Homes, shops, parking places'), { rest: 0, busy: 'both' },
      ['behave', { rule: 'left_zone' }, ['snap', {}, ['face', { wait: 5 }, {
        known: ['mark', { label: t('Motorbike taken by somebody you know') }, END],
        stranger: [['speak', { text: t('Stop! You are on camera and the owner has been told.'), volume: 100 }, END], ['zalo', { text: t('A stranger is taking a motorbike at {camera}, {time}!', K), retry: 2 }, END]],
        unsure: [['notice', { text: t('A motorbike left its place at {camera}, {time}. Please check now.', K), loud: true }, END], ['zalo', { text: t('A motorbike left its place at {camera}, {time}. The face was not clear.', K), retry: 2 }, END]],
      }]]]),
    T('post', 'seat', t('Nobody at the post'), t('Counters, reception, guard posts'), { from: '08:00', to: '17:30', rest: 900 },
      ['clock', { every: 300 }, ['snap', {}, ['ask', { question: t('Is the work place in the picture empty, with nobody at it?') }, {
        yes: [['tele', { text: t('Nobody at {camera}, {time}. {answer}', K) }, END], ['mark', { label: t('Nobody at the post') }, END]],
        no: END,
        unsure: ['mark', { label: t('Look at whether somebody is there') }, END],
      }]]]),
    T('family-guard', 'shield', t('24/7 Family Guard: family, stranger & covered face'), t('Homes'), { rest: 0, busy: 'both' },
      ['see', { class: 'person', hold: 2 }, ['face', { wait: 6 }, {
        known: ['mark', { label: t('Family member arrived') }, END],
        stranger: ['snap', { object: true }, ['once', { gap: 30 }, { yes: [['tele', { text: t('ALERT: Stranger detected at {camera}, {time}!', K), retry: 2 }, END], ['notice', { text: t('Stranger detected at {camera}, {time}', K), loud: true }, END]], no: END }]],
        unsure: ['snap', { object: true }, ['once', { gap: 30 }, { yes: ['ask', { fail: 'yes', question: t('Is this person covering their face (mask, helmet, hood), lurking, climbing the gate, or peering into the house?') }, {
          yes: [['tele', { text: t('ALERT: Covered-face or suspicious person at {camera}, {time}. {answer}', K), retry: 2 }, END], ['notice', { text: t('Covered-face or suspicious person at {camera}, {time}', K), loud: true }, END]],
          no: ['mark', { label: t('Passer-by, face not clear') }, END],
          unsure: ['tele', { text: t('Check {camera} at {time}: person seen, face hidden or unclear.', K) }, END],
        }], no: END }]],
      }]]),
  ];
}
export const blankFlow = () => emptyFlow(t('New scenario'), 'workflow', defaultsOf('start'));
