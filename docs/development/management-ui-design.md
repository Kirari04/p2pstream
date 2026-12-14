# Management UI design system

Use the shared components under `web/management/src/components/kit/` for page structure and the Naive UI controls used by the surrounding view. The paths below are relative to `web/management/`.

## Principles

- **Flat, not boxed.** The page, sidebar and top bar share one background.
  A page has at most one level of bordered surface. Inside a card, group with
  spacing, hairline dividers or a muted fill (`--app-panel-muted`), never
  another bordered card.
- **One title per thing.** A page has one `PageHeader`. A section has one
  heading. Don't repeat the page title as a card title, and don't stack an
  eyebrow, a heading, a card title and a table caption for the same table.
- **Sentence case.** Every label, button, tab, title, menu item and column
  header: "Save changes", "Add rate-limit rule", "API tokens". Only the first
  word, proper nouns and acronyms (WAF, TLS, API, DNS, ACME…) are capitalized.
  No uppercase eyebrows. "Management TLS" keeps its name.
- **One accent.** Indigo (`--app-accent`) is for the primary action, links,
  focus and the current selection. Status colors (`--app-success`,
  `--app-warning`, `--app-error`) only ever mean status.
- **Quiet empties.** When a value is unavailable, show `—` with a short
  sentence-case reason ("No traffic yet"). Don't show `0 B/s` noise or lone
  dashes.
- **Numbers are tabular.** Use `font-variant-numeric: tabular-nums`. Use the
  monospace font only for identifiers (IDs, fingerprints, versions, hosts) and
  for values in monitor tiles.

## Tokens

All colors come from the CSS custom properties in `src/styles.css` (light and
dark) and the Naive UI overrides in `src/theme/naive.ts`. Never hard-code hex
values in components.

| Token | Use |
| --- | --- |
| `--app-bg` / `--app-shell` | page, sidebar and top bar background |
| `--app-panel` | the single raised surface (cards, drawers, tables) |
| `--app-panel-muted` | inset groups inside a card, monitor tiles, code blocks |
| `--app-border-subtle` | default hairline: card borders, dividers, table rows |
| `--app-border` | input borders and stronger separators only |
| `--app-text` / `--app-text-muted` | primary and secondary text |
| `--app-hover` | hover and selected-row backgrounds |

Use 6px corners for controls, 8px for cards and 10px for modals.

## Type scale

| Role | Size / weight |
| --- | --- |
| Page title (`PageHeader`) | 1.1875rem / 600 |
| Section title (`SectionCard`) | 0.9375rem / 600 |
| Body | 0.875rem |
| Secondary / descriptions | 0.8125rem, muted |
| Meta, table detail | 0.75rem, muted |
| Metric value | 1.375rem / 600 (strip); 1.125rem mono (tiles) |

## Building blocks

- Use `kit/PageHeader` for the page title and optional description. Put primary actions in the `actions` slot and navigation in `tabs`. Use the default slot for context below the title.
- Use `kit/PageTabs` with a label and sections. Each section has a key, label and path. Use `activePrefix` for nested routes. For examples, see `src/views/ProxyConfig.vue` and `src/views/TrafficPolicies.vue`.
- Use `kit/StatusDot` with a tone and text label. Pair an `AttentionList` with actions that take the operator to the relevant configuration or diagnostics.
- Use `kit/FilterBar`, `kit/RowActions` and `kit/EmptyState` for list controls and empty results. Provide the row subject and a reason for disabled actions.
- Use `ui/AccessibleSelect` for labelled choices and `ui/SegmentedControl` for mutually exclusive buttons. Use `.command-block` on a `pre` for shell commands.
- Existing views also use `ui/SectionCard`, `ui/MetricStrip` and `ui/MetricCard`. Keep the surrounding page structure consistent when extending those views.

## Layout

The main column is centered and capped at 100rem. The sidebar groups destinations under Observe, Configure and System. The environment selector moves to the top bar when the full sidebar is unavailable.

Declare nested destinations in `children` in `src/lib/managementNavigation.ts`. Check the route in `src/router.ts` and the page tabs together. For example, Traffic Policy → WAF has separate routes for rules, captcha providers, GeoIP and trusted proxies. Keep the primary action relevant to the selected page.

## Patterns

- **Tables:** `NDataTable size="small"` inside a flush `SectionCard`
  (row hairlines only; don't set `single-line=false`). Responsive `role="table"`
  grids that stack into labelled cells on phones, as used by the Traffic
  Policy rule lists, are an accepted alternative. Long exact values in such a
  grid open in a full-width expansion row after the data row
  (`PolicyExactValues`), never inside a narrow cell. Set
  `scroll-x` to the real column sum, keep it within the card at 1280px, pin
  the actions column with `fixed: "right"`, and shorten long IDs with
  `clip-text` plus a `title` attribute.
- **Row actions:** at most one inline action that needs attention, then
  Edit. Put everything else, including Delete, in a "More" menu
  (`aria-label="More actions for …"`). Destructive buttons outside menus use
  `type="error" secondary` with a text label.
- **Field-row remove buttons** inside editors show the icon plus a visible
  "Remove" label, with a specific `aria-label` ("Remove response header").
- **Editors:** a right-hand `NDrawer` with `editor-drawer` and
  `editorDrawerWidth()`, sticky `editor-drawer-actions` (Cancel, then
  primary).
- **Modals:** only for confirmations and one-shot reveals. Always use
  `modalCardStyle()` plus `modalScrollableContentStyle()`.
- **Diagrams:** show what a node is with a neutral muted icon, never a color.
  Color on a node means live status only (cache hit, agent offline).

## Accessibility and test contracts

Keep existing accessible names, `aria-*` attributes, `data-testid` values and
visible button labels that the Playwright specs rely on (`e2e/`,
`e2e-isolated/`, `docs-screenshots/`). If you rename one, update the spec in
the same change.

## Untrusted text

Hostnames, paths, headers, error details, agent names and anything else
derived from public traffic or remote environments are attacker-controlled.
Keep rendering them through `diagnosticExcerpt` / `diagnosticInspectionText`
(`src/lib/diagnosticText.ts`) inside `<bdi dir="ltr">` where the code already
does. A redesign must never swap those for raw interpolation or `v-html`.
