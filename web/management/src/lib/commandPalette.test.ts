import { describe, expect, test } from "bun:test";
import {
  groupCommandPaletteMatches,
  matchCommandPaletteItems,
  navigationCommandItems,
  navigationCommandPath,
  type CommandPaletteItem,
} from "@/lib/commandPalette";

const items: CommandPaletteItem[] = [
  { id: "navigate:/overview", title: "Overview", group: "Go to" },
  { id: "navigate:/proxy/sites", title: "Proxy › Sites", group: "Go to", keywords: ["Proxy", "Sites", "/proxy/sites"] },
  { id: "navigate:/proxy/listeners", title: "Proxy › Listeners", group: "Go to", keywords: ["Proxy", "Listeners"] },
  { id: "environment:0", title: "Local", group: "Environment", hint: "Current", current: true },
  { id: "environment:4", title: "staging-cluster", group: "Environment" },
  { id: "theme:dark", title: "Use dark theme", group: "Appearance", keywords: ["theme", "night"] },
  { id: "action:refresh", title: "Refresh dashboard and proxy configuration", group: "Actions" },
  {
    id: "action:logout",
    title: "Log out…",
    group: "Session",
    disabled: true,
    disabledReason: "Another operation is still running.",
  },
];

describe("matchCommandPaletteItems", () => {
  test("returns every item in source order for an empty query", () => {
    const matches = matchCommandPaletteItems(items, "   ");
    expect(matches.map((match) => match.item.id)).toEqual(items.map((item) => item.id));
    expect(matches.every((match) => match.titleRanges.length === 0)).toBe(true);
  });

  test("ranks word-start title matches above keyword matches", () => {
    const matches = matchCommandPaletteItems(items, "the");
    const ids = matches.map((match) => match.item.id);
    // "theme" at a word start in the title beats the keyword-only match.
    expect(ids[0]).toBe("theme:dark");

    const listeners = matchCommandPaletteItems(items, "liste");
    expect(listeners.map((match) => match.item.id)[0]).toBe("navigate:/proxy/listeners");
  });

  test("requires every term to match and combines highlight ranges", () => {
    const matches = matchCommandPaletteItems(items, "proxy sites");
    expect(matches.map((match) => match.item.id)).toEqual(["navigate:/proxy/sites"]);
    const [match] = matches;
    expect(match?.titleRanges).toEqual([
      [0, 5],
      [8, 13],
    ]);
  });

  test("matches hints and groups with lower scores than titles", () => {
    const matches = matchCommandPaletteItems(items, "current");
    expect(matches.map((match) => match.item.id)).toEqual(["environment:0"]);

    const bySection = matchCommandPaletteItems(items, "appearance");
    expect(bySection.map((match) => match.item.id)).toEqual(["theme:dark"]);
  });

  test("keeps disabled items so their reason stays discoverable", () => {
    const matches = matchCommandPaletteItems(items, "log out");
    expect(matches.map((match) => match.item.id)).toEqual(["action:logout"]);
    expect(matches[0]?.item.disabledReason).toContain("still running");
  });

  test("merges overlapping highlight ranges", () => {
    const matches = matchCommandPaletteItems(
      [{ id: "x", title: "Rate Limits", group: "Go to" }],
      "rate ate",
    );
    expect(matches[0]?.titleRanges).toEqual([[0, 4]]);
  });
});

describe("groupCommandPaletteMatches", () => {
  test("buckets matches by group in first-seen order", () => {
    const groups = groupCommandPaletteMatches(matchCommandPaletteItems(items, ""));
    expect(groups.map((group) => group.group)).toEqual([
      "Go to",
      "Environment",
      "Appearance",
      "Actions",
      "Session",
    ]);
    expect(groups[0]?.matches).toHaveLength(3);
  });
});

describe("navigationCommandItems", () => {
  test("flattens every destination including children", () => {
    const commands = navigationCommandItems("/overview");
    const ids = commands.map((item) => item.id);
    expect(ids).toContain("navigate:/overview");
    expect(ids).toContain("navigate:/proxy/sites");
    expect(ids).toContain("navigate:/policies/waf");
    expect(ids).toContain("navigate:/settings/management-tls");
    expect(commands.find((item) => item.id === "navigate:/overview")?.current).toBe(true);
    expect(commands.find((item) => item.id === "navigate:/proxy/sites")?.title).toBe("Proxy › Sites");
  });

  test("reaches every WAF page and keeps the WAF entry on its rules path", () => {
    const commands = navigationCommandItems("/policies/waf/geoip");
    const byId = new Map(commands.map((item) => [item.id, item]));
    expect(byId.get("navigate:/policies/waf")?.title).toBe("Traffic Policy › WAF");
    expect(byId.get("navigate:/policies/waf")?.current).toBeFalsy();
    expect(byId.get("navigate:/policies/waf/captcha-providers")?.title).toBe("WAF › Captcha Providers");
    expect(byId.get("navigate:/policies/waf/geoip")?.title).toBe("WAF › GeoIP");
    expect(byId.get("navigate:/policies/waf/geoip")?.current).toBe(true);
    expect(byId.get("navigate:/policies/waf/trusted-proxies")?.keywords).toContain("Traffic Policy");
    expect(matchCommandPaletteItems(commands, "geoip")[0]?.item.id).toBe("navigate:/policies/waf/geoip");
    expect(matchCommandPaletteItems(commands, "captcha")[0]?.item.id).toBe("navigate:/policies/waf/captcha-providers");
  });

  test("marks the active child destination as current", () => {
    const commands = navigationCommandItems("/#/proxy/listeners");
    expect(commands.find((item) => item.id === "navigate:/proxy/listeners")?.current).toBe(true);
    expect(commands.find((item) => item.id === "navigate:/overview")?.current).toBeFalsy();
  });
});

describe("navigationCommandPath", () => {
  test("extracts navigation targets and rejects other ids", () => {
    expect(navigationCommandPath("navigate:/proxy/sites")).toBe("/proxy/sites");
    expect(navigationCommandPath("theme:dark")).toBeNull();
  });
});
