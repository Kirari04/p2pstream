import { expect, test } from "@playwright/test";
import { authenticate } from "./helpers/auth";
import { connectRPC } from "./helpers/connect";
import { chooseNaiveSelectOption } from "./helpers/naive";

test("edits direct target and forward-auth destination policies independently", async ({ page }, testInfo) => {
  const baseURL = testInfo.project.use.baseURL as string;
  await authenticate(page, baseURL);
  const name = `destination-${testInfo.project.name}`;
  const { site } = await connectRPC<{ site: { id: string } }>(page.request, baseURL, "CreatePublicSite", {
    name, enabled: true,
  });
  await connectRPC(page.request, baseURL, "CreatePublicAccessProvider", {
    name, enabled: true, providerType: "PUBLIC_ACCESS_PROVIDER_TYPE_FORWARD_AUTH",
    forwardAuthUrl: "https://auth.example.test/verify",
  });

  await page.goto("/#/proxy/sites");
  await page.getByTestId(`site-row-${site.id}`).getByRole("button", { name: `Edit site ${name}` }).click();
  const workspace = page.getByRole("dialog", { name: "Site workspace", exact: true });
  await workspace.getByRole("button", { name: "Add the first route" }).click();
  const route = page.getByRole("dialog", { name: "Add route" });
  await route.getByLabel("Path prefix").fill("/private");
  const mode = route.getByRole("combobox", { name: "Target 1 destination policy" });
  await chooseNaiveSelectOption(page, mode, "Allow specific IPs and networks");
  const save = route.getByRole("button", { name: "Create route" });
  await expect(save).toBeDisabled();
  const networks = route.getByRole("textbox", { name: /allowed IP addresses/i });
  await networks.fill("127.0.0.1\n".repeat(257));
  await expect(save).toBeDisabled();
  await networks.fill("fd00::a/64\n127.0.0.1");
  await save.click();
  await expect(route).toBeHidden();
  await workspace.getByRole("button", { name: "Edit route" }).click();
  const edit = page.getByRole("dialog", { name: "Edit route" });
  await expect(edit.getByRole("textbox", { name: /allowed IP addresses/i })).toHaveValue("127.0.0.1/32\nfd00::/64");
  await chooseNaiveSelectOption(page, edit.getByRole("combobox", { name: "Target 1 transport" }), "Agent");
  await expect(edit.getByText("Destination policy", { exact: true })).toBeHidden();
  await chooseNaiveSelectOption(page, edit.getByRole("combobox", { name: "Target 1 transport" }), "Direct");
  await edit.getByRole("button", { name: "Cancel" }).click();
  await expect(edit).toBeHidden();

  await page.goto("/#/policies/access");
  const editProvider = page.getByRole("button", { name: `Edit identity provider ${name}` });
  await editProvider.click();
  const provider = page.getByRole("dialog", { name: "Edit identity provider" });
  await chooseNaiveSelectOption(page, provider.getByRole("combobox", { name: "Forward-auth destination policy" }), "Public IP addresses only");
  await provider.getByRole("button", { name: "Save changes" }).click();
  await expect(provider).toBeHidden();
  await editProvider.click();
  await expect(provider.getByText("Public IP addresses only", { exact: true })).toBeVisible();
});
