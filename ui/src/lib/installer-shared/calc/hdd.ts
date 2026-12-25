// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Disk space for continuous recording. Sizes are decimal (1 TB = 10^12 bytes), as disks
// are sold.

/** Share of the disk left free for the file system and bitrate peaks. */
export const HDD_RESERVE = 0.1;
export const DISK_SIZES_TB = [1, 2, 4, 6, 8, 10, 12, 16, 18];

export type HddInput = { cameras: number; mbps: number; days: number; hoursPerDay: number };

export function hddNeed({ cameras, mbps, days, hoursPerDay }: HddInput) {
  const seconds = Math.min(24, Math.max(0, hoursPerDay)) * 3600 * Math.max(0, days);
  const recordedTb = (Math.max(0, cameras) * Math.max(0, mbps) * 1e6 / 8) * seconds / 1e12;
  const diskTb = recordedTb / (1 - HDD_RESERVE);
  const largest = DISK_SIZES_TB[DISK_SIZES_TB.length - 1];
  // The epsilon keeps an exact fit (say 4.000000000001 TB) on the 4 TB disk.
  const single = DISK_SIZES_TB.find((tb) => tb >= diskTb - 1e-9);
  return {
    recordedTb,
    diskTb,
    disk: single ? { count: 1, sizeTb: single } : { count: Math.ceil(diskTb / largest - 1e-9), sizeTb: largest },
  };
}
