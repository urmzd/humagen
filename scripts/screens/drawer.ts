import type { Page } from "playwright-core";

/** Opens the phone's drawer with the button every page has, a session included (DES-172). */
export async function openDrawer(page: Page): Promise<void> {
  await page.getByRole("button", { name: /^Open sidebar/ }).click();
}
