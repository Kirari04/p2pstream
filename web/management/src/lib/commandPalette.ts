import {
  MANAGEMENT_NAVIGATION,
  normalizeManagementPath,
  type ManagementNavigationItem,
} from "@/lib/managementNavigation";

/**
 * A single executable entry in the command palette. Items are plain data so
 * sources and matching stay testable without a component tree.
 */
export type CommandPaletteItem = Readonly<{
  id: string;
  /** Visible primary label. */
  title: string;
  /** Section heading the item renders under ("Go to", "Environment", …). */
  group: string;
  /** Extra matching vocabulary that is not displayed. */
  keywords?: readonly string[];
  /** Quiet trailing context, e.g. the parent section or "Current". */
  hint?: string;
  /** Marks the currently active destination/environment/theme. */
  current?: boolean;
  disabled?: boolean;
  disabledReason?: string;
}>;

export type CommandPaletteMatch = Readonly<{
  item: CommandPaletteItem;
  score: number;
  /** Half-open [start, end) ranges inside item.title to highlight. */
  titleRanges: ReadonlyArray<readonly [number, number]>;
}>;

const WORD_START_SCORE = 220;
const SUBSTRING_SCORE = 120;
const KEYWORD_SCORE = 60;
const GROUP_SCORE = 30;
const CURRENT_TIEBREAK = 1;

function isWordStart(text: string, index: number): boolean {
  if (index === 0) return true;
  const previous = text[index - 1] ?? "";
  return !/[\p{L}\p{N}]/u.test(previous);
}

function substringRange(haystack: string, term: string): readonly [number, number] | null {
  const lower = haystack.toLowerCase();
  let from = 0;
  let best: readonly [number, number] | null = null;
  for (;;) {
    const at = lower.indexOf(term, from);
    if (at < 0) break;
    if (isWordStart(lower, at)) return [at, at + term.length];
    best ??= [at, at + term.length];
    from = at + 1;
  }
  return best;
}

type TermMatch = Readonly<{ score: number; range: readonly [number, number] | null }>;

function matchTerm(item: CommandPaletteItem, term: string): TermMatch | null {
  const titleRange = substringRange(item.title, term);
  if (titleRange) {
    const wordStart = isWordStart(item.title.toLowerCase(), titleRange[0]);
    return { score: wordStart ? WORD_START_SCORE : SUBSTRING_SCORE, range: titleRange };
  }
  for (const keyword of item.keywords ?? []) {
    if (keyword.toLowerCase().includes(term)) return { score: KEYWORD_SCORE, range: null };
  }
  if (item.hint?.toLowerCase().includes(term)) return { score: KEYWORD_SCORE, range: null };
  if (item.group.toLowerCase().includes(term)) return { score: GROUP_SCORE, range: null };
  return null;
}

function mergeRanges(ranges: Array<readonly [number, number]>): Array<readonly [number, number]> {
  const sorted = [...ranges].sort((a, b) => a[0] - b[0]);
  const merged: Array<[number, number]> = [];
  for (const [start, end] of sorted) {
    const last = merged.at(-1);
    if (last && start <= last[1]) {
      last[1] = Math.max(last[1], end);
    } else {
      merged.push([start, end]);
    }
  }
  return merged;
}

/**
 * Rank palette items against a query. Every whitespace-separated term must
 * match the title, keywords, hint, or group; title matches at word starts rank
 * highest. An empty query returns every item in source order.
 */
export function matchCommandPaletteItems(
  items: readonly CommandPaletteItem[],
  query: string,
): CommandPaletteMatch[] {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (terms.length === 0) {
    return items.map((item) => ({ item, score: 0, titleRanges: [] }));
  }

  const matches: CommandPaletteMatch[] = [];
  for (const item of items) {
    let score = 0;
    const ranges: Array<readonly [number, number]> = [];
    let failed = false;
    for (const term of terms) {
      const result = matchTerm(item, term);
      if (!result) {
        failed = true;
        break;
      }
      score += result.score;
      if (result.range) ranges.push(result.range);
    }
    if (failed) continue;
    if (item.current) score += CURRENT_TIEBREAK;
    matches.push({ item, score, titleRanges: mergeRanges(ranges) });
  }

  // Stable by construction: Array.prototype.sort is stable, so equal scores
  // keep their source order.
  return matches.sort((a, b) => b.score - a.score);
}

export type CommandGroup = Readonly<{
  group: string;
  matches: readonly CommandPaletteMatch[];
}>;

/** Group ranked matches by their section, preserving rank order inside each. */
export function groupCommandPaletteMatches(matches: readonly CommandPaletteMatch[]): CommandGroup[] {
  const groups = new Map<string, CommandPaletteMatch[]>();
  for (const match of matches) {
    const bucket = groups.get(match.item.group);
    if (bucket) {
      bucket.push(match);
    } else {
      groups.set(match.item.group, [match]);
    }
  }
  return [...groups.entries()].map(([group, grouped]) => ({ group, matches: grouped }));
}

export const NAVIGATE_COMMAND_PREFIX = "navigate:";

/**
 * One palette item per navigation destination, leaves before parents so
 * "Sites" outranks "Proxy" only through its own match quality.
 */
export function navigationCommandItems(currentPath: string): CommandPaletteItem[] {
  const path = normalizeManagementPath(currentPath);
  // Keyed by destination path: a parent whose path equals its first child's
  // path (e.g. Proxy → Sites) yields one entry, preferring the leaf label.
  const byPath = new Map<string, CommandPaletteItem>();

  const push = (item: ManagementNavigationItem, trail: readonly string[]) => {
    const itemPath = normalizeManagementPath(item.path);
    const existing = byPath.get(itemPath);
    if (!existing || trail.length > 0) {
      byPath.set(itemPath, {
        id: `${NAVIGATE_COMMAND_PREFIX}${item.path}`,
        title: trail.length > 0 ? `${trail.at(-1)} › ${item.label}` : item.label,
        group: "Go to",
        keywords: [...trail, item.label, item.path],
        current: itemPath === path,
      });
    }
    for (const child of item.children ?? []) {
      push(child, [...trail, item.label]);
    }
  };

  for (const group of MANAGEMENT_NAVIGATION) {
    for (const item of group.items) push(item, []);
  }
  return [...byPath.values()];
}

/** Extract the destination path from a navigation command id, if it is one. */
export function navigationCommandPath(id: string): string | null {
  return id.startsWith(NAVIGATE_COMMAND_PREFIX) ? id.slice(NAVIGATE_COMMAND_PREFIX.length) : null;
}
