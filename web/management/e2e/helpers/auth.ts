import { fixtureCredential } from "../../playwright.credentials";
import { expect, type Page } from "@playwright/test";
import { connectRPC, connectRPCResponse } from "./connect";

type GetSetupStateResponse = {
  setupRequired?: boolean;
};

export type AuthenticateOptions = {
  managementPort?: string;
  managementBaseURL?: string;
  setupToken?: string;
  username?: string;
  password?: string;
  waitForEnvironmentSelect?: boolean;
};

export const defaultUsername = "admin";
export const defaultPassword = fixtureCredential("PLAYWRIGHT_ADMIN_PASSWORD");

export async function authenticate(page: Page, appBaseURL: string, options: AuthenticateOptions = {}) {
  const managementPort = options.managementPort ?? process.env.PLAYWRIGHT_MANAGEMENT_PORT ?? "19081";
  const managementBaseURL = options.managementBaseURL ?? `https://localhost:${managementPort}`;
  const username = options.username ?? defaultUsername;
  const password = options.password ?? defaultPassword;
  const setupState = await connectRPC<GetSetupStateResponse>(
    page.request,
    managementBaseURL,
    "GetSetupState",
    {},
  );
  if (setupState.setupRequired) {
    await connectRPCResponseWithRetry(page, managementBaseURL, "SetupAdmin", {
      username,
      password,
    }, options.setupToken ? { "X-P2PStream-Setup-Token": options.setupToken } : {});
  }
  const loginResponse = await connectRPCResponseWithRetry(page, managementBaseURL, "Login", {
    username,
    password,
  });
  const sessionCookie = sessionCookieFromHeader(loginResponse.headers()["set-cookie"] ?? "");
  await page.context().addCookies([{
    name: "p2pstream_session",
    value: sessionCookie,
    url: appBaseURL,
    httpOnly: true,
    secure: appBaseURL.startsWith("https:"),
    sameSite: "Lax",
  }]);
  await page.goto("/");
  // "/" redirects to the overview asynchronously; let it settle so a following
  // page.goto() to another hash route isn't overwritten by the late redirect.
  await expect(page).toHaveURL(/#\/overview$/);
  if (options.waitForEnvironmentSelect !== false) {
    await expect(page.locator('[data-testid="environment-select"]:visible, [data-testid="environment-select-compact"]:visible')).toBeVisible();
  }
}

export function sessionCookieFromHeader(header: string): string {
  const match = /(?:^|,\s*)p2pstream_session=([^;]+)/.exec(header);
  expect(match, `missing session cookie in ${header}`).not.toBeNull();
  return decodeURIComponent(match?.[1] ?? "");
}

async function connectRPCResponseWithRetry(page: Page, baseURL: string, method: string, payload: Record<string, unknown>, headers: Record<string, string> = {}) {
  let lastError: unknown;
  for (let attempt = 0; attempt < 6; attempt += 1) {
    try {
      return await connectRPCResponse(page.request, baseURL, method, payload, headers);
    } catch (error) {
      lastError = error;
      if (!String(error).includes("database is locked")) {
        throw error;
      }
      await page.waitForTimeout(250 * (attempt + 1));
    }
  }
  throw lastError;
}
