# VNVR design system

Source of truth for the desktop and mobile interface. Tokens live in [tokens.json](tokens.json); run `node ui/scripts/build-tokens.mjs` after editing it to regenerate `ui/src/styles/tokens.css`. Component styles are in `ui/src/styles/components.css`; open [ui/preview/index.html](../preview/index.html) to see every component in both themes.

VNVR is an open-source app for viewing, controlling and recording cameras from many vendors, on Windows, macOS and phones. The interface is calm, dark by default and built for long monitoring sessions: neutral charcoal surfaces, a slim top bar on the same ground, pill buttons, underlined tabs, and content grouped into titled sections. Video is always the brightest thing on screen.

## Themes

- Two themes, **Dark** (default, first in `tokens.json`) and **Light**. Follow the OS setting until the user picks one in Settings › General › Appearance; then store and use their choice.
- Set the theme with `data-theme="dark"` or `data-theme="light"` on `<html>`. Never hard-code a colour: every value is a token.
- Everything video (`video-bg`, `video-scrim`, `on-video`, `video-ring`) look the same in both themes.

## Language and translation

The interface is written in **English**, and the English text is the translation key. Translations are plain JSON loaded at runtime, so adding or fixing a language never needs a rebuild.

- Wrap every user-facing string: `t("Add device")`, `t("Signal lost")`. The key is the exact English sentence, in sentence case.
- Catalogs are flat files per language: `locales/vi.json` → `{"Add device": "Thêm thiết bị", "Signal lost": "Mất tín hiệu"}`. English needs no file; a missing translation falls back to the English key.
- The app loads catalogs from its bundled `locales/` folder and then from the user's data folder (`%APPDATA%/VNVR/locales` on Windows, `~/Library/Application Support/VNVR/locales` on macOS), so a community translation can be dropped in and picked up on the next launch.
- Variables use named placeholders, never string concatenation: `t("Viewing {count} cameras", {count})`. Plurals use ICU syntax inside the English key: `t("{count, plural, one {# camera} other {# cameras}}", {count})`.
- When one English word has two meanings, add a context: `t("Record", {context: "verb"})` is stored as `"Record|verb"`.
- Write whole sentences as one key; never build a sentence from fragments ("Turn " + "off"). Keep keys free of markup: put links and bold text in the component, not in the string.
- `vnvr-core` returns errors as a stable code plus an English message; the interface shows `t(message)`.
- Leave room for longer text: Vietnamese runs about 20–30% longer than English. Buttons and tabs grow; never truncate a label.
- Numbers, dates and times go through `Intl` with the user's locale and the date and time format chosen in Settings, never through `t()`.

## Voice

- Plain, calm and specific. Say what happened and what to do: "Vendor P2P is still on. Turn it off before handover."
- Sentence case everywhere except the overline style and LIVE / REC badges.
- Name things the way installers do: recorder (NVR), channel, main / sub stream, preset. Explain a technical term once, in the help text.
- No exclamation marks, no emoji, no blame ("You entered the wrong password" → "Wrong password").

## Colour

- Grounds step up in lightness: `bg-000` window → `bg-100` cards and sidebars → `bg-200` inputs, soft pills and hovered rows → `bg-300` pressed and active segments.
- Text: `ink` primary, `ink-muted` secondary and field labels, `ink-subtle` timestamps and counts. All three hold 4.5:1 on the grounds their notes name, in both themes.
- `brand` (sapphire) is for the active tab underline, links and focus; `brand-fill` (`#2563eb` with white `on-brand-fill`) is for the one primary action and checked switches so dark-mode controls stay rich rather than pastel. `brand-soft` is the fill of soft pills ("Edit", "Manage →") and selected rows.
- Status colours always come with a word or icon: `ok` green (online, passed), `warn` amber, `danger` red, `live` red fill only for LIVE / REC. Because green and red can look alike, a status colour never stands alone: it always comes with its word or icon.
- Tone fills (`tone-indigo`, `tone-teal`, `tone-amber`, `tone-orange`) are only for FeatureCards. Keep one tone per concept: Hub is sapphire (`tone-indigo`), Standalone teal, Connect to a Hub amber, Installer mode orange.
- UI surfaces use no gradients and no glow (reserved solely for the VNVR brand mark). Depth comes from surface steps and `line-100` borders; `shadow-overlay` is only for menus, popovers and dialogs.

## Type

- **Be Vietnam Pro** for the interface (designed for Vietnamese diacritics, so translations render correctly) and **JetBrains Mono** for data: IP and MAC addresses, channel numbers, timestamps, bitrates. Both load from Google Fonts; the desktop app bundles the files.
- Styles: `display` for onboarding, `title-lg` page titles at the top of the content area, `title` section headings, `heading` card titles, `body` default, `body-sm` help text, `label` controls, `overline` short uppercase labels, `data` / `data-sm` for machine values.

## Layout and shape

- Spacing steps of 4: `space-1` 4px to `space-6` 32px. Cards pad `space-5`; sections stack `space-6` apart; video tiles sit `space-2` apart on `bg-000`.
- Radius: `radius-full` for every button, switch and badge; `radius-lg` (8px) for cards and dialogs; `radius-md` for inputs, rows and video tiles; `radius-sm` for chips over video and the LIVE badge.
- Desktop controls are `control-md` (32px) and inputs `control-lg` (40px). The PTZ pad and the mobile app use `touch-min` (44px).
- Page anatomy: TopBar (one 48px row, no hero or title band) → page title (`title-lg`) and Tabs (optional) → stacked Sections, each a heading with a 20px icon above a bordered card. The Live Wall replaces the sections with a tile grid and a DeviceTree sidebar.

## Focus and motion

- Keyboard focus is a 2px solid `focus` ring with a 2px offset; over video use `video-ring`. It holds 3:1 on every surface in both themes.
- Motion is functional only (menus, dialogs, 150 ms). With reduced motion on, nothing animates.

## Iconography

- Use **Lucide** (ISC licence) at 16px in controls and 20px beside section headings, 1.75 stroke, `currentColor`.
- The icons in these previews are simplified stand-ins drawn for this system; replace them with the matching Lucide icons when building the app.

## Logo

- Single shared master icon: [logo/vnvr-icon.svg](logo/vnvr-icon.svg) (`1024×1024`, full-bleed 4 straight 90° corners with no pre-cut rounding, Cyber Sapphire gradient `#6366f1 → #2563eb → #06b6d4`, full lens: a light chamfer ring and dark-sapphire dome glass fill the tile like a security camera's lens, with the 3D optical-fold **V**, white optical ring + red REC core at its centre). The lens fills about 90% of the tile (chamfer ring r 459 of 512) so it reads in the Dock beside other apps. Sizes 16–48 px use [logo/vnvr-icon-small.svg](logo/vnvr-icon-small.svg). Leave corner clipping to the host container (`border-radius: var(--radius-sm)` in the TopBar, squircle on macOS/iOS, circle on social avatars, or `tauri icon` at build time).
- Small-size icon: [logo/vnvr-icon-small.svg](logo/vnvr-icon-small.svg) for **16–48 px** (TopBar, favicon, small app icons, the 16–48 px layers of `icon.ico` and `icon.icns`, so the Windows taskbar and Finder lists show it). The master full lens simplified: corners built in (`rx 224`), the lens at the master's proportion (ring r 392 of 512) so the gradient frames it, a thicker chamfer ring, no glints or thin inner ring, and the V about 15% larger than in the master. Use the master icon from 64 px up.
- Always write the brand name in all-caps **`VNVR`** (never `vNVR`, which implies "virtual NVR"). Set the wordmark in **Be Vietnam Pro 700**, or use the standalone lockups [logo/vnvr-lockup-dark.svg](logo/vnvr-lockup-dark.svg) and [logo/vnvr-lockup-light.svg](logo/vnvr-lockup-light.svg). For the macOS menu bar / system tray use [logo/vnvr-tray.svg](logo/vnvr-tray.svg) (the lens ring around the V and REC dot, so it is not mistaken for a Vietnamese input-method icon; rendered to `src-tauri/icons/tray.png`). Windows and Linux trays are not tinted by the system, so they use [logo/vnvr-tray-color.svg](logo/vnvr-tray-color.svg), the small full-lens mark on the brand tile (`tray-color.png` 32 px for Windows, `tray-color-64.png` for Linux). For 1-colour uses (VNVR Box silkscreen, Android themed and iOS tinted icons), use [logo/vnvr-mono.svg](logo/vnvr-mono.svg): the lens ring, V and REC dot. See the full design board in [../preview/logo.html](../preview/logo.html) and [logo/vnvr-brand-sheet.svg](logo/vnvr-brand-sheet.svg).

## Components

### TopBar

One compact 48px row across the top of every window. It uses the system ground (`bg-100` with a `line-100` bottom border), so it changes with the theme and never competes with video.

- **Left:** the `vnvr-icon-small.svg` mark (`28×28`, corners in the SVG) and the `VNVR` wordmark at 17px, 10px apart; a separator; then where you are: the site name on the Live Wall ("Kho Q7 · 16 cameras"), or a back button and a breadcrumb on inner pages ("Settings / Remote access"). The current page is `ink` 600, parents `ink-muted`.
- **Right:** main destinations as quiet pill links (`ink-muted`, 28px); the current one gets a `bg-200` pill and `aria-current="page"`. Then the role badge of this computer (Hub / Standalone), and icon buttons for language, alerts (with a `live` dot when unread) and account.
- No page title row and no hero: page titles live inside the content area, above the first Section.
- Controls that act on the content (grid layout, filters, date) go in a toolbar under the bar, not in it.
- **Consumer provides:** current destination, breadcrumb, role, unread count. Labels go through `t()`.

### Tabs

Switches between views of the same page. Underline style: inactive `ink-muted`, active `ink` with a 3px `brand` underline over a `line-100` hairline.

- 15px, weight 600; `space-5` between tabs. Use `role="tablist"` / `role="tab"` / `aria-selected` and arrow-key navigation.
- An optional count line under the tabs ("12 devices") in `ink-subtle`.
- Don't: use tabs for actions, or more than 7 tabs (use the sidebar).

### Section

The building block of every settings, device and Hub page: a heading with a 20px icon sits **outside** a bordered card.

- Heading: `title` (20px, 600) with a 20px icon, `space-3` gap, then the card `space-3` below.
- Card: `bg-100`, 1px `line-100` border, `radius-lg`, `space-5` padding, no shadow. Inside, a card title (15px, 600) can carry a soft pill action ("Edit", "Manage →").
- Read mode shows facts as a key–value grid: key in `ink-muted` 13px, value in `ink` 14px, three columns on desktop.
- One `vn-banner` per card at most, for a warning or error that needs action: first sentence bold states the fact, the second says what to do.
- Sections stack with `space-6` between them.

### FeatureCard

A solid-colour card for a big, rare choice: the role of this computer, onboarding paths, Installer mode. Never for lists of devices or everyday navigation.

- Fill is one tone token (`tone-teal`, `tone-indigo`, `tone-amber`, `tone-orange`) with `on-tone` text (`on-tone-amber` on amber). No gradients; depth comes from one or two large `vn-feature__shape` blocks in the text colour at 10% opacity, kept to the top-right.
- Content sits at the bottom: title (20px, 700), one or two lines of description, a footer with a short fact and a round go button.
- Selected: a 2px `brand` ring outside a `bg-000` gap (`aria-pressed="true"`). An optional flag on the top edge ("RECOMMENDED", "NEW") uses `bg-000` with `ink` text.
- Use 2–4 cards in a row; keep the same tone for the same concept everywhere (Hub is always indigo).

### Button

Triggers an action. Every button is a pill (`radius-full`). Sentence case, verb first: "Add device", "Export clip".

- `vn-btn--primary`: brand fill, `on-brand` text. At most one per view, for the thing the view is for.
- Default: `bg-200` fill. Secondary actions next to a primary.
- `vn-btn--soft`: `brand-soft` pill with brand text, 28px tall. Inline actions beside a section or card title ("Edit", "Manage →").
- `vn-btn--outline`: `line-200` border, for a third action or on busy grounds.
- `vn-btn--ghost`: toolbars and Cancel. `vn-btn--danger`: Revoke, Delete, Disconnect (soft red fill, never solid red).
- Sizes: default `control-md`; `vn-btn--lg` (`control-lg`) for the main action of a dialog, wizard or feature card; add `vn-btn--block` to fill the card width.
- **Consumer provides:** the `<button>`, a translated label (`t("Add device")`), an optional 16px icon; `aria-label` for icon-only buttons.

### SegmentedControl

Picks one of 2–6 short, mutually exclusive options that change the view in place: grid layout, stream (Main / Sub), relay mode.

- A pill track (`bg-200`); the selected segment is a `bg-100` pill with a `line-100` edge and `ink` text.
- Each option is a `<button aria-pressed>` inside `role="group"` with an `aria-label`. Grid shortcuts (1–9) go in the tooltip.
- Don't: use it for navigation between pages (use Tabs) or for more than 6 options (use a select).

### Switch

Turns a setting on or off immediately, with no Save step. The label says what is on ("Prevent sleep while Hub is on").

- A real `<input type="checkbox">` inside `label.vn-switch`, followed by `.vn-switch__track`; the focus ring draws on the track.
- On: `brand` track, `on-brand` knob. Off: `bg-300` track with a `line-200` border.
- Don't: use inside a form with a Save button (use a checkbox), or for two named modes (use SegmentedControl).

### Field

A labelled input or select with optional help or error text. 40px tall (`control-lg`), `radius-md`, `bg-100` fill and a `line-200` border.

- Structure: `.vn-field` > `label` + `.vn-input` (input or `select`) + `.vn-field__help`. Always a visible label; placeholders only show a format example.
- Addresses, URLs and keys use `vn-input--mono`.
- Error: `vn-field--error`, `aria-invalid`, `aria-describedby` on the help text, which says what is wrong and how to fix it.
- Lay fields out three per row in a Section card (`vn-grid`).

### StatusBadge

A short status word, always with text: colour never carries the meaning alone.

- `vn-badge--live`: streaming or recording right now (square-cornered, `live` fill, uppercase LIVE / REC). Never for errors.
- `vn-badge--ok`: online, connected, check passed (green `ok`). `--warn`: signal lost, default password, vendor P2P on. `--danger`: login failed, check failed, revoked.
- `vn-badge--brand`: the role of this computer. Neutral: connection path and codec facts.
- Add the dot for states that change live.

### CameraTile

One camera in the Live Wall or single view. Video is always on `video-bg`, in both themes; overlays are `video-scrim` chips with `on-video` text.

- Top-left: camera name. Top-right: LIVE / REC, or "Viewed remotely". Bottom-left: mono data chip (channel, stream, resolution or clock). Bottom-right: actions on hover (PTZ, snapshot, maximize).
- States: `vn-tile--selected` (2px `video-ring`: the tile keyboard and PTZ act on), `vn-tile--offline` (warn icon and the words "Signal lost"), `vn-tile--remote` (2px `ok` ring plus the chip, so the person at the Hub sees who is watching).
- Keep overlays in the corners; never cover the centre.
- **Consumer provides:** the `<video>` element (WebRTC or MSE), name, channel, state.

### Timeline

The 24-hour playback track for one camera and one day.

- Track `bg-200`; recorded spans are `brand` bars at 60%; event ticks are 2px: `warn` person, `ok` vehicle; the playhead is `ink`.
- Axis and clock in mono `data-sm`; always show the legend.
- Click or drag to seek, scroll to zoom 24h → 1h, arrow keys step one frame when paused. Times follow the user's time format setting.
- **Consumer provides:** recorded spans, events with type and time, the playhead time.

### PtzPad

Pan, tilt, zoom and presets for the selected camera.

- 3×3 grid of round `touch-min` buttons; the centre returns home. Press and hold moves, release stops; the core also stops the camera if no command arrives for 500 ms.
- Keyboard: arrows pan/tilt, `+` / `-` zoom, `1`–`8` presets, when the tile is selected.
- Shown only for cameras that report PTZ: hide it, don't disable it.

### DeviceTree

The sidebar list of recorders and their channels. Drag a channel onto a tile to show it there.

- Group row: device name (13px, 600) and address in mono `ink-subtle`. Channel row: status dot (`ok`, `warn`, `danger`), name, channel number in mono.
- Selected channel: `brand-soft` row with `aria-current`. Status is also shown on the tile and in a tooltip, never by the dot alone.

## Card patterns

Feature cards (`vn-feature`) carry a pattern drawn by `CardArt.svelte`: soft layered shapes in the top right, so the title and text at the bottom stay readable. Every pattern is VNVR's own drawing of something the product does:

| Pattern | Motif | Use it for |
|---|---|---|
| `lens` | lens barrel, rings, aperture | cameras, live view |
| `signal` | one point broadcasting | Hub, remote access |
| `wall` | tilted grid of tiles, one live | live wall, many cameras |
| `shield` | layered shield with a check | security, passwords |
| `scan` | radar sweep finding a box | AI detection |
| `nodes` | linked devices | LAN, scan, recorders |
| `wave` | ribbons like a timeline | playback, recording |
| `orbit` | rounded blocks and a point of light | anything else |

```svelte
<div class="vn-feature vn-feature--indigo">
  <CardArt pattern="signal" />
  <h3>{t('Turn on Hub')}</h3>
  <p>…</p>
</div>
```

Tones: `indigo`, `teal`, `orange`, `amber` (dark text), `violet`, `rose`, `green`, `slate`. Each tone sets `--art-a` (soft) and `--art-b` (vivid), the two colours a pattern draws with; the card itself is lit from the top right and deepens toward the bottom left. Pick a different pattern and tone for cards that sit side by side.

**Contrast on tone cards.** Everything on a tone card uses the card's text colour: `on-tone` (white), or `on-tone-amber` (near black) on amber. Never put a page colour (`ink`, `ink-muted`, `brand`, `ok`, `warn`) on a tone: it was chosen for `bg-100` and disappears on violet or red. Buttons, chips, badges and notes inside a tone card sit on translucent white (translucent black on amber); the primary action is a plain `vn-btn` (light pill). Secondary lines use opacity, not a grey. `components.css` applies this to everything inside `.vn-feature`, so a component placed in a tone card needs no extra colours. The art scales with the card's height, so it works on tall cards and wide banners alike.
