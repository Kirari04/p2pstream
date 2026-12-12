# p2pstream Management Design System

## Direction

A quiet instrument panel for self-hosted infrastructure. The dashboard borrows Linear's restraint — hairline structure, compact navigation, disciplined typography — while keeping an identity of its own: warm graphite surfaces, an iris-indigo accent reserved for location and action, and IBM Plex as the voice of the product. Operational truth leads every page; decoration never competes with state.

## Scene

An operator at a desk moves between daylight setup work and low-light troubleshooting, focused on finding the source of a problem without losing context; first visit follows the operating-system theme and an explicit preference remains available.

## Typography

- IBM Plex Sans is the single UI family; IBM Plex Mono is reserved for addresses, identifiers, paths, snippets, and aligned technical values.
- Fixed product scale: 0.75rem metadata, 0.8125rem secondary UI and table cells, 0.875rem body, 1rem section headings, 1.1875rem page headings (semibold, −0.015em tracking).
- Regular for body, medium for controls, semibold for hierarchy, tabular numerals for operational data.
- Body copy uses at least 1.5 line height and explanatory text stays within 70ch.

## Color

- Light: warm near-white workspace `#f6f6f7`, white content panels, graphite ink `#202023`, hairline borders `#e9e9ea`/`#dededf`.
- Dark: near-black workspace `#121214`, charcoal panels `#19191c`, near-white ink `#ececef`.
- Accent is iris indigo (`#4f4fc8` light / `#9292f1` dark) and communicates current location, links, focus, and the primary action only. The brand mark is graphite, not accent.
- Semantic green, amber, red, and blue always pair color with a label, icon, or status text; enabled/disabled and health states render as dot + text, not filled badges.
- Text and controls meet WCAG AA in both themes; placeholder copy receives body-text contrast.

## Layout

- The desktop top bar keeps breadcrumbs, Search, appearance, and refresh on one line. The sidebar account menu holds the source link and sign-out.
- The environment switcher sits at the top of the sidebar. A compact switcher in the top bar keeps it reachable when navigation collapses or moves into a mobile drawer.
- The sidebar groups primary destinations under Observe, Configure, and System. Page tabs and Search open subsection routes. Tablet uses an icon rail, and mobile uses a modal drawer.
- Sub-navigation inside a page is one pattern: a route-driven hairline tab strip (PageTabs) with optional quiet count badges, never metric-card grids acting as tabs.
- 4px spacing base with 8–12px inside controls, 16–24px inside sections, 24–32px between major page regions.
- Prefer dividers, alignment, and surface changes over wrapping every group in a card. Never nest cards. Radii: 6px controls, 8px cards, 10px modals. No shadows on resting surfaces.

## Components

- Shared structure comes from the app-owned kit in `web/management/src/components/kit/` (PageHeader, PageTabs, FilterBar, RowActions, StatusDot, AttentionList, EmptyState, DisclosureSection, KeyValueList) layered over Naive UI primitives; views compose these instead of restating local header, tab, or empty-state markup.
- Page headers establish location with one 1.1875rem heading, at most one line of context, and one primary action. Page copy never repeats the tab label or the section card title.
- Status summaries are compact horizontal facts or hairline-divided columns, never hero metric-card grids; summary tiles that duplicate a table below them are removed.
- Attention rows explain what happened and link to the surface that can verify or fix it. A healthy system collapses to a single quiet line, not a celebratory panel.
- Tables keep their semantic columns, support horizontal scrolling, and move secondary row actions into a consistent quiet action cluster; destructive row actions are secondary buttons gated by confirmation dialogs, not red-filled icons.
- Substantial configuration uses a right-side editor drawer on desktop and a full-screen editor on mobile. Short confirmations and secret reveals remain dialogs.
- Empty states state why the area is empty and provide the next safe action; dashed hairline frames mark no-data regions. Loading uses skeletons shaped like the eventual content.
- Link to documentation for reference material such as traffic policy execution order.

## Interaction & Motion

- A command palette (Ctrl/Cmd+K, plus a visible Search control on every width) reaches every destination and safe actions: switch environment, set theme, refresh data, collapse navigation, log out (confirm-gated). Arrow keys drive an aria-activedescendant listbox; Escape restores focus to the opener.
- Sidebar navigation supports ArrowUp/ArrowDown/Home/End roving focus across visible destinations.
- State transitions use 150–200ms ease-out motion; no page-load choreography or decorative movement.
- Focus is never removed. Drawers and dialogs trap focus and restore it to their trigger.
- Hover adds confirmation but never carries unique functionality. Coarse pointers receive at least 44px hit targets.
- Destructive actions name the object and consequence; disabled actions expose the reason.
- Respect `prefers-reduced-motion` by removing nonessential transforms and shortening transitions.

## Content

- Voice is concise, calm, and specific. Use “Log in,” “Create route,” “Save changes,” and “Delete listener,” not generic “Continue,” “Submit,” or “OK” where the outcome can be named.
- Errors state what happened and what the operator can do next without blaming them.
- Use Listener, Route, Target, Agent, Traffic Policy, Environment, and API Token consistently.
- No filler sentences under headings; a description earns its place by adding information the heading does not carry.

## Security and Data Rendering

- Never use `v-html` or DOM HTML insertion for runtime/server values.
- Preserve hostile and unusually long values as escaped text; use wrapping, clipping, and explicit disclosure for layout safety.
- Do not construct executable links from listener-controlled values.
- After mutations, present refreshed server data as authoritative and surface discrepancies as errors rather than silently normalizing the display.
