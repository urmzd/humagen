import type { Page } from "playwright-core";

/**
 * Opens the phone's drawer as a person does on the page at hand: with its
 * button, or in a session, whose header holds Back in its place, by a swipe
 * from the screen's left edge.
 */
export async function openDrawer(page: Page): Promise<void> {
  const button = page.getByRole("button", { name: /^Open sidebar/ });
  const back = page.getByTestId("phone-back");
  await button.or(back).first().waitFor();
  if (await button.isVisible()) return button.click();
  await page.evaluate(() => {
    const touch = (clientX: number) =>
      new Touch({ identifier: 1, target: document.body, clientX, clientY: 400 });
    const from = touch(4);
    const to = touch(160);
    document.body.dispatchEvent(
      new TouchEvent("touchstart", { touches: [from], changedTouches: [from], bubbles: true }),
    );
    document.body.dispatchEvent(
      new TouchEvent("touchend", { touches: [], changedTouches: [to], bubbles: true }),
    );
  });
}
