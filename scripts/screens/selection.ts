import assert from "node:assert/strict";
import type { Locator, Page } from "playwright-core";

/** Where something is on screen, to the pixel, once nothing on the page moves. */
export async function topOf(at: Locator): Promise<number> {
  await at.evaluate((el) =>
    Promise.all(
      el.ownerDocument
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
        .map((a) => a.finished.catch(() => undefined)),
    ),
  );
  return Math.round((await at.boundingBox())?.y ?? -1);
}

/**
 * The selection bar (DES-176): whole and in view. On a phone it stands on the
 * bottom edge in place of the places, each control at least 44px.
 */
export async function assertSelectionBar(page: Page, bar: Locator): Promise<void> {
  const view = page.viewportSize();
  const box = await bar.boundingBox();
  assert.ok(view && box, "the selection bar is on screen");
  assert.ok(box.x >= 0 && box.x + box.width <= view.width, "the bar fits the window");
  const cut = await bar.evaluate((el) =>
    [...el.querySelectorAll("output, button")]
      .filter((part) => {
        const own = part.getBoundingClientRect();
        const all = el.getBoundingClientRect();
        return own.left < all.left - 1 || own.right > all.right + 1;
      })
      .map((part) => part.textContent || part.getAttribute("aria-label")),
  );
  assert.deepEqual(cut, [], "nothing in the bar is cut");
  if (view.width >= 768) return;
  assert.ok(Math.abs(box.y + box.height - view.height) <= 1, "the bar stands on the bottom edge");
  assert.equal(await page.locator("main > [data-phone-tabs]").isVisible(), false);
  for (const control of await bar.locator("button, label").all()) {
    const size = await control.boundingBox();
    assert.ok(size && size.width >= 44 && size.height >= 44, "each control is 44px or more");
  }
}
