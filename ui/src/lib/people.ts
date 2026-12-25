// Known people: words and pictures for the UI.
import { t } from './i18n.svelte.ts';
import type { FaceAddResult, FaceReason, KnownPerson, Passer } from '../core/index.ts';

/** The core sends JPEG; the demo draws SVG. */
export function faceSrc(b64: string | undefined): string {
  if (!b64) return '';
  return `data:${b64.startsWith('PHN2') ? 'image/svg+xml' : 'image/jpeg'};base64,${b64}`;
}

export function faceReason(r: FaceReason): string {
  switch (r) {
    case 'no_face':
      return t('No face was found. Use a picture where the face is clear and looks towards the camera.');
    case 'many_faces':
      return t('There is more than one face. Crop the picture so only this person is in it.');
    case 'small':
      return t('The face is too small. Take the picture closer.');
    case 'turned':
      return t('The face is turned too far away. Turn a little towards the camera.');
    case 'dark':
      return t('The face is too dark. Use more light.');
    case 'bright':
      return t('The face is too bright. Avoid light shining straight on it.');
    default:
      return t('The face is blurred. Hold still and take it again.');
  }
}

/** Why somebody who walked past was not recognised, and what helps. */
export function passerWhy(p: Passer, like: string): string {
  switch (p.why) {
    case 'no_face':
      return t('A person was seen, but not their face: turned away, covered or too far.');
    case 'small':
      return t('The face was too small. Move the camera closer or lower.');
    case 'turned':
      return t('The face was turned to the side. Add pictures from this side.');
    case 'near':
      return like
        ? t('A little like {name}, but not enough to be sure. More pictures help.', { name: like })
        : t('A little like somebody in the list, but not enough to be sure. More pictures help.');
    default:
      return t('Not like anybody in the list.');
  }
}

/** What to tell about a picture that was kept, or '' when all is well. */
export function faceWarning(r: FaceAddResult, name: string): string {
  if (r.like) return t('This face looks a lot like {other}. VNVR may mix them up; add more clear pictures of both.', { other: r.like });
  if (r.unlike) return t('This face looks different from the other pictures of {name}. Check that it is the same person.', { name });
  return '';
}

/** Pictures that count: made with the face model in use. */
export const usable = (p: KnownPerson): number => p.faces.filter((f) => !f.stale).length;

/** Longest side a picture is sent at: enough for the face, small enough to send. */
export const MAX_SIDE = 1600;

/** Size that fits MAX_SIDE. */
export function fit(w: number, h: number, max = MAX_SIDE): [number, number] {
  const k = Math.min(1, max / Math.max(w, h, 1));
  return [Math.max(1, Math.round(w * k)), Math.max(1, Math.round(h * k))];
}

/** Reads a picked picture upright, shrinks it, and returns a JPEG in base64. */
export async function readPicture(file: Blob): Promise<string> {
  const bmp = await createImageBitmap(file, { imageOrientation: 'from-image' });
  const [w, h] = fit(bmp.width, bmp.height);
  const c = document.createElement('canvas');
  c.width = w;
  c.height = h;
  c.getContext('2d')!.drawImage(bmp, 0, 0, w, h);
  bmp.close();
  return c.toDataURL('image/jpeg', 0.92).split(',')[1];
}
