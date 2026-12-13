import type { GlobalThemeOverrides } from "naive-ui";

export type ThemeMode = "system" | "light" | "dark";
export type ResolvedThemeMode = Exclude<ThemeMode, "system">;

export const themeStorageKey = "p2pstream:management-theme";

const radius = "6px";
const fontFamily = '"IBM Plex Sans", ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif';
const monoFamily = '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace';

export const lightThemeOverrides: GlobalThemeOverrides = {
  common: {
    fontFamily,
    fontFamilyMono: monoFamily,
    borderRadius: radius,
    borderRadiusSmall: "4px",
    primaryColor: "#4f4fc8",
    primaryColorHover: "#4646b8",
    primaryColorPressed: "#3d3da5",
    primaryColorSuppl: "#6a6ade",
    successColor: "#1a7f4e",
    warningColor: "#99551a",
    errorColor: "#cc3340",
    infoColor: "#2563eb",
    bodyColor: "#f6f6f7",
    cardColor: "#ffffff",
    modalColor: "#ffffff",
    popoverColor: "#ffffff",
    tableColor: "#ffffff",
    textColorBase: "#202023",
    textColor1: "#202023",
    textColor2: "#3f3f46",
    textColor3: "#6b6b74",
    placeholderColor: "#6b6b74",
    placeholderColorDisabled: "#a0a0a8",
    borderColor: "#dededf",
    dividerColor: "#e9e9ea",
  },
  Button: {
    fontWeight: "500",
    borderRadiusMedium: radius,
  },
  Card: {
    borderRadius: "8px",
    color: "#ffffff",
    colorEmbedded: "#f4f4f5",
    borderColor: "#e9e9ea",
  },
  DataTable: {
    thColor: "#ffffff",
    tdColorHover: "#f6f6f7",
    borderColor: "#e9e9ea",
  },
  Modal: {
    borderRadius: "10px",
  },
};

export const darkThemeOverrides: GlobalThemeOverrides = {
  common: {
    fontFamily,
    fontFamilyMono: monoFamily,
    borderRadius: radius,
    borderRadiusSmall: "4px",
    primaryColor: "#9292f1",
    primaryColorHover: "#a4a4f4",
    primaryColorPressed: "#8080e8",
    primaryColorSuppl: "#b6b6f7",
    successColor: "#43c383",
    warningColor: "#e0a04c",
    errorColor: "#f0767f",
    infoColor: "#6cb0f4",
    bodyColor: "#121214",
    cardColor: "#19191c",
    modalColor: "#1c1c20",
    popoverColor: "#1c1c20",
    tableColor: "#19191c",
    textColorBase: "#ececef",
    textColor1: "#ececef",
    textColor2: "#c7c7cd",
    textColor3: "#9c9ca6",
    placeholderColor: "#9c9ca6",
    placeholderColorDisabled: "#6b6b74",
    borderColor: "#2e2e33",
    dividerColor: "#26262b",
  },
  Button: {
    fontWeight: "500",
    borderRadiusMedium: radius,
  },
  Card: {
    borderRadius: "8px",
    color: "#19191c",
    colorEmbedded: "#202024",
    borderColor: "#26262b",
  },
  DataTable: {
    thColor: "#19191c",
    tdColorHover: "#202024",
    borderColor: "#26262b",
  },
  Modal: {
    borderRadius: "10px",
  },
};
