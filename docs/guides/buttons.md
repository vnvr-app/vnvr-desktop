# Buttons

Classes are in `ui/src/styles/components.css`. Every button is a pill.

| Use | Class |
|---|---|
| The one main action of a card, step or dialog | `vn-btn vn-btn--primary` |
| Other actions beside it | `vn-btn` |
| Back, Cancel, leave | `vn-btn vn-btn--ghost` |
| Delete or anything that loses data | `vn-btn vn-btn--danger`, behind a confirmation |
| A small action inside a list row or a banner | `vn-btn vn-btn--soft` or `vn-btn--sm` |

Rules:

- Buttons on one row have the same height. `--soft` and `--sm` are 28 px, the
  others 32 px, `--lg` 40 px: do not mix them on a row.
- One primary button per group.
- An action is a button, not a text link. `app-link` only opens a record that is
  named inside a sentence or a table.
- On a row, Back comes first and the primary action last.
