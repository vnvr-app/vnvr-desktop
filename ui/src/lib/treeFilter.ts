// Text matching for the device list on the left (device-tree.ts, filterTree).
// Vietnamese is typed with or without its marks, so both sides are
// compared without them: "phong khach" finds "PHÒNG KHÁCH".

/** Lower case, without accents; đ is d. */
export function fold(s: string): string {
  return s
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/đ/gi, 'd')
    .toLowerCase()
    .trim();
}
