// Turns a core error into a sentence for the user. Known codes get the
// interface's own wording; anything else shows the core's English message
// through t(), as the contract allows.

import { ErrorCode } from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { t } from './i18n.svelte.ts';

// The core's messages for a device added through a vendor cloud (core
// app.go); their keys are listed in i18n/strings.ts for the extractor.
const CLOUD_MESSAGES = new Set([
  'The vendor cloud does not know this serial number, or the device is offline. Check the serial number and that P2P is on in the device.',
  'Could not connect to the device through P2P. Try again, or from another network.',
  'The device is not taking sign-ins through P2P at the moment. This does not mean that the password is wrong. Wait a minute, then try again.',
  'The camera did not answer. It checks the password before it connects: check the user name and password (the safety code on the label, unless you changed it), and that the camera is online.',
]);

export const isCloudMessage = (m: string): boolean => CLOUD_MESSAGES.has(m);

// The core's other sentences that say more than their code does.
const RTSP_DIGEST = 'The camera only accepts SHA-256 sign-in for video, which VNVR cannot play yet. In the camera\'s settings, set RTSP authentication to MD5 (digest), then try again.';

/** The video is encrypted in a way no password opens (core app.go). */
export const VIDEO_FOREIGN = "This device encrypts its video in a way VNVR cannot open. Turn that encryption off in the device's settings.";
const UNSUPPORTED_MESSAGES = new Set([RTSP_DIGEST, VIDEO_FOREIGN, 'The recorder refused the request for recordings. Check that this account may play back recordings, then try again.']);

/** The device encrypts its video and VNVR cannot open it as things stand. */
export function isSealed(e: unknown): boolean {
  const err = RpcError.from(e);
  return err.code === ErrorCode.VideoKey || err.message === VIDEO_FOREIGN;
}

// Why a recording folder was refused (core app/recording.go).
const FOLDER_MESSAGES = new Set([
  'The folder with this recording is not connected.',
  'The network folder refused the user name or password.',
  'The folder does not answer. Check that the NAS is on and connected to the network.',
  'This folder cannot be used for recordings. Choose another folder.',
  'The VNVR service cannot see this drive letter. For a network drive, type its address, such as \\\\server\\camera.',
]);

// A camera of this computer (core app/webcams.go).
const WEBCAM_MESSAGES = new Set([
  'Add a camera of this computer in the VNVR app on this computer.',
  'This camera is not connected to this computer.',
  "The system does not let VNVR use this camera. Allow VNVR in the system's privacy settings for the camera, then try again.",
  'Another app is using this camera. Close it, then try again.',
  'The phone is not sending. Open VNVR on the phone and turn on its camera there.',
  'This camera gives no picture. Unplug it, plug it in again, then try again.',
]);

// The shell's messages (src-tauri core_link.rs) when the core was reached but
// did not answer: the service is running, so "check that it is running" would
// mislead (a device call through vendor P2P can be slow over the internet).
const SHELL_TIMEOUT = 'The VNVR service did not answer in time.';
const SHELL_LOST = 'Lost the connection to the VNVR service.';

/** Text for a CoreUnavailable error from the shell. */
export function unavailableText(err: RpcError): string {
  if (err.message === SHELL_TIMEOUT) return t('The VNVR service did not answer in time. Try again.');
  if (err.message === SHELL_LOST) return t('Lost the connection to the VNVR service. Try again.');
  return t('Cannot reach the VNVR service. Check that it is running.');
}

// Receiving a handover (core handover_receive.go, installer/handover); shown
// whatever their code. Listed in i18n/strings.ts for the extractor.
const HANDOVER_MESSAGES = new Set([
  'This is not a VNVR receive code',
  'This code or package is from a newer VNVR. Update the app.',
  'The receive code has expired',
  'The handover package is damaged or not a handover package',
  'The handover package has a wrong signature',
  'The handover package was made for another receive code',
  'The handover package has expired',
  'Too much to hand over at once. Choose fewer projects or devices.',
  'Open Receive handover to make a receive code first',
  'No handover package is waiting',
  'The list changed. Check it again, then accept.',
  'Enter the password of this device first (Edit device)',
]);

export function errorText(e: unknown): string {
  const err = RpcError.from(e);
  if (HANDOVER_MESSAGES.has(err.message) || FOLDER_MESSAGES.has(err.message) || WEBCAM_MESSAGES.has(err.message)) return t(err.message);
  switch (err.code) {
    case ErrorCode.CoreUnavailable:
      return unavailableText(err);
    case ErrorCode.Unauthorized:
      return t('The VNVR service did not accept this app. Restart the app.');
    case ErrorCode.Forbidden:
      return t('This computer is not allowed to do that.');
    case ErrorCode.NotFound:
      return t('This item no longer exists.');
    case ErrorCode.DeviceAuth:
      return t('Wrong user name or password.');
    case ErrorCode.DeviceLocked:
      return t('The device has locked this account. Wait a few minutes and try again.');
    case ErrorCode.Unreachable:
      // Vendor cloud failures say which step failed; show the core's wording.
      if (CLOUD_MESSAGES.has(err.message)) return t(err.message);
      return t('Cannot connect to the device. Check the address and that it is on this network.');
    case ErrorCode.Unsupported:
      if (UNSUPPORTED_MESSAGES.has(err.message)) return t(err.message);
      return t('This device is not supported yet.');
    case ErrorCode.Invalid:
      // "Missing or not valid" would send the person looking for an empty field.
      if (err.message === 'Device already added') return t('This device is already in your list.');
      return t('Some details are missing or not valid.');
    default:
      return t(err.message);
  }
}

/**
 * errorText for adding or editing a device. For a stream address, "not found"
 * is the camera refusing its path, not a missing item in the list.
 */
export function deviceErrorText(e: unknown, rtsp: boolean): string {
  if (rtsp && RpcError.from(e).code === ErrorCode.NotFound && RpcError.from(e).message === 'Channel not found') {
    return t('The camera has no video stream at this path. Check the path after the port, for example after :554/');
  }
  return errorText(e);
}
