// Interface strings already fixed by the design system. Feature code calls t()
// directly where the text is shown; this list only seeds the first catalogs
// and the extractor until the screens exist.
import { t } from './index.ts';

export const seedStrings = () => [
  // Navigation
  t('Live wall'), t('Playback'), t('Hub'), t('Settings'), t('Back'), t('Language'), t('Alerts'), t('Account'),
  t('General'), t('Devices'), t('Remote access'), t('Security'), t('About'),
  // Roles of this computer
  t('Standalone'), t('Connect to a Hub'), t('Customer setup'), t('Recommended'),
  t('Watch and record on this computer. Nothing leaves your network.'),
  t('Let your phone and other computers view cameras through this one.'),
  t('View cameras through a VNVR Box or a self-hosted Hub elsewhere.'),
  t('Scan, add and secure every device, then hand over to the owner.'),
  // Actions
  t('Add device'), t('Scan network'), t('Export clip'), t('Cancel'), t('Revoke'), t('Disconnect'),
  t('Edit'), t('Manage'), t('Turn on Hub'), t('Snapshot'), t('Connecting…'),
  // Status
  t('Online'), t('Signal lost'), t('Wrong password'), t('Recorded'), t('Person'), t('Vehicle'),
  // Settings
  t('Self-hosted relay'), t('Leave empty to use VNVR Cloud.'), t('Device password'),
  t('This is the vendor default. Change it before handover.'),
  t('Keep running when the window is closed'), t('Prevent sleep while Hub is on'), t('Notify me when a person is detected'),
  t('Vendor P2P is still on.'), t('The recorder keeps calling the vendor cloud. Turn it off before handover.'),
  t('Self-hosted'), t('LAN only'), t('Main'), t('Home'), t('Cameras'), t('Day'), t('Previous day'), t('Next day'), t('Stop'), t('Searching recordings…'), t('Pick a camera on the left.'), t('No recordings on this day.'), t('Click the timeline to play.'), t('Timeline'), t('Recording'), t('Event'), t('Show in folder'), t('Picture saved: {name}'), t('Clip saved: {name} ({size})'), t('Save picture'), t('Record from here'), t('Stop recording'), t('Zoom'), t('Zoom in'), t('Zoom out'), t('Whole day'), t('No recording'), t('Open on the live wall'), t('Original'), t('Right-click to stretch to the tile'), t('Right-click to show the original aspect ratio'), t('HD'), t('SD'), t('Main stream, full resolution'), t('Sub stream, lower resolution'), t('Zoom in'), t('Zoom out'), t('Presets'),
  // Core messages shown as they are (lib/errors.ts)
  t('The vendor cloud does not know this serial number, or the device is offline. Check the serial number and that P2P is on in the device.'),
  t('Could not connect to the device through P2P. Try again, or from another network.'),
  t('The camera only accepts SHA-256 sign-in for video, which VNVR cannot play yet. In the camera\'s settings, set RTSP authentication to MD5 (digest), then try again.'),
  t('The camera did not answer. It checks the password before it connects: check the user name and password (the safety code on the label, unless you changed it), and that the camera is online.'),
  // Receiving a handover (lib/errors.ts)
  t('This is not a VNVR receive code'),
  t('This code or package is from a newer VNVR. Update the app.'),
  t('The receive code has expired'),
  t('The handover package is damaged or not a handover package'),
  t('The handover package has a wrong signature'),
  t('The handover package was made for another receive code'),
  t('The handover package has expired'),
  t('Too much to hand over at once. Choose fewer projects or devices.'),
  t('Open Receive handover to make a receive code first'),
  t('No handover package is waiting'),
  t('The list changed. Check it again, then accept.'),
  t('Enter the password of this device first (Edit device)'),
  // Backups (core/internal/app/backup.go)
  t('Backups are not available on this computer'), t('The passphrase does not open this backup'), t('This file is not a VNVR backup, or it is damaged'), t('VNVR cannot write to this folder'), t('Set a backup passphrase first'), t('A backup is already running'), t('The file was not found'), t('The passphrase needs at least 8 characters'), t('Pick a VNVR backup file (.vnvrbak)'),
  // The web interface (core/internal/web and core/web.ts)
  t('Cancelled: the password was not typed.'), t('Type the administrator password to continue'), t('This folder is outside the folders of this server'), t('Not available in the web interface'),
  t('{count, plural, one {# camera} other {# cameras}}', { count: 0 }),
  t('{count, plural, one {# device} other {# devices}}', { count: 0 }),
];
