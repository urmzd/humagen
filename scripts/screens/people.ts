import type { Page } from "playwright-core";
import { defaultCopy } from "../../packages/components/src/copy.ts";

// People as an admin of a server that keeps given roles reads it, dressed in
// the browser: development sign-in has one person, and no roles to give.

const words = defaultCopy.directory;
const toGive = ["viewer", "operator", "manager", "admin"];
const hours = (n: number) => new Date(Date.now() - n * 3_600_000).toISOString();

const people = [
  {
    subject: "person:ADA",
    name: "Ada Vale",
    handle: "ada-vale",
    roles: ["admin"],
    policy_roles: ["admin"],
  },
  {
    subject: "person:BO",
    name: "Bo Reyes",
    handle: "bo-reyes",
    roles: ["operator"],
    given_role: "operator",
  },
  {
    subject: "person:CY",
    name: "Cy Lund",
    handle: "cy-lund",
    roles: ["viewer", "admin"],
    policy_roles: ["viewer"],
    given_role: "admin",
  },
  { subject: "person:DEE", name: "Dee Okafor", handle: "dee-okafor", roles: [] },
  { subject: "okta|eli", name: "Eli Marsh", handle: "eli-marsh", roles: [] },
].map((p) => ({ ...p, picture: null, seen_at: hours(3) }));

const waiting = [
  {
    subject: "person:FOX4GQ2MZP7LQKD5WVNB3XRTY6",
    name: "Fox Mulder",
    first_seen: hours(2),
    seen_at: hours(2),
  },
  {
    subject: "person:WALT7KD3RTYH2QMPZ6CVBN4XSE",
    name: "Walter Skinner",
    first_seen: hours(30),
    seen_at: hours(26),
  },
];

const link =
  "https://humagen.example.com/join#k3v9t2m7q5x8r4n6w1z0b2c4d6.Zk1pV0xQe7RtYw3uJmN8sLbC5dHfGa2iKo9TqXvM4nE";
const open = (id: string, address: string, role: string, days: number) => ({
  id,
  address,
  role,
  invited_at: hours(days * 24),
  expires_at: hours(-(7 - days) * 24 - 1),
});
const invites = [
  open("one", "monica.reyes@example.com", "operator", 0),
  open("two", "john.doggett@field-office.example.com", "viewer", 5),
];

async function dress(
  page: Page,
  refusal?: string,
  invited: { emails: boolean; blocked?: string } = { emails: true },
): Promise<void> {
  const { emails, blocked } = invited;
  await page.route(/\/api\/v1\/invites(?:\?|$)/, (route) =>
    route.fulfill({
      json:
        route.request().method() === "GET"
          ? { invites, emails }
          : { invite: invites[0], emailed: emails, ...(emails ? {} : { link }) },
    }),
  );
  await page.route(/\/api\/v1\/invites\/check/, (route) =>
    route.fulfill({ json: blocked ? { blocked: true, domain: blocked } : { blocked: false } }),
  );
  await page.route(/\/api\/v1\/people(?:\?|$)/, (route) =>
    route.fulfill({
      json: route.request().url().includes("view=waiting")
        ? {
            people: [],
            next: null,
            waiting,
            total: waiting.length,
            grants: [],
            roles_to_give: toGive,
          }
        : { people, next: null, roles_to_give: toGive },
    }),
  );
  await page.route(/\/api\/v1\/role-grants\//, (route) =>
    refusal
      ? route.fulfill({
          status: 409,
          contentType: "application/problem+json",
          json: { status: 409, code: "last_admin", detail: refusal },
        })
      : route.fulfill({ status: 204 }),
  );
  await page.reload();
}

async function invite(page: Page, address: string): Promise<void> {
  await page.getByRole("button", { name: words.invite.action, exact: true }).click();
  await page.getByLabel(words.invite.address).fill(address);
}

/** Someone with no role yet, at the page of an invite's link. */
async function arrive(page: Page, proof: "sign_in" | "code" | "none" | "over"): Promise<void> {
  await page.route(/\/api\/v1\/me$/, (route) =>
    route.fulfill({
      json: {
        principal: { subject: "person:MONICA", tenant: "default", kind: "user", name: "Monica" },
        permissions: null,
      },
    }),
  );
  await page.route(/\/api\/v1\/me\/invite(?:\/code|\/join)?$/, (route) => {
    if (proof === "over")
      return route.fulfill({
        status: 404,
        contentType: "application/problem+json",
        json: { status: 404, code: "invite_over", detail: "This invite no longer works." },
      });
    return route.request().url().endsWith("/invite")
      ? route.fulfill({
          json: { role: "operator", address: "m***@example.com", proof, expires_at: hours(-24) },
        })
      : route.fulfill({ status: 204 });
  });
  await page.evaluate(() => window.location.replace("/join#one.secret"));
  await page.reload();
}

const picker = (page: Page, name: string) =>
  page.getByRole("button", { name: new RegExp(`^${words.give.label(name)}`) });

export const peopleScreens = [
  {
    name: "people",
    path: "/settings/people",
    act: async (page: Page) => {
      await dress(page);
      await page.getByText("Bo Reyes", { exact: true }).waitFor();
    },
  },
  {
    name: "people-waiting",
    path: "/settings/people/waiting",
    act: async (page: Page) => {
      await dress(page);
      await page.getByText("Fox Mulder", { exact: true }).waitFor();
    },
  },
  {
    name: "people-invites",
    path: "/settings/people/waiting",
    act: async (page: Page) => {
      await dress(page);
      await page.getByText("monica.reyes@example.com").scrollIntoViewIfNeeded();
      await page
        .locator('[data-invite="one"]')
        .getByRole("button", { name: defaultCopy.more })
        .click();
      await page.getByRole("menuitem", { name: words.invite.withdraw }).waitFor();
    },
  },
  {
    name: "people-invite",
    path: "/settings/people",
    act: async (page: Page) => {
      await dress(page);
      await invite(page, "monica.reyes@example.com");
      await page.getByRole("button", { name: words.invite.send }).waitFor();
    },
  },
  {
    name: "people-invite-blocked",
    path: "/settings/people",
    act: async (page: Page) => {
      await dress(page, undefined, { emails: true, blocked: "example.com" });
      await invite(page, "monica.reyes@field-office.example.org");
      await page.getByText(words.invite.blocked("example.com")).waitFor();
    },
  },
  {
    name: "people-invite-link",
    path: "/settings/people",
    act: async (page: Page) => {
      await dress(page, undefined, { emails: false });
      await invite(page, "monica.reyes@example.com");
      await page.getByRole("button", { name: words.invite.create }).click();
      await page.getByRole("button", { name: words.invite.copy }).waitFor();
    },
  },
  {
    name: "join",
    path: "/join",
    act: async (page: Page) => {
      await arrive(page, "sign_in");
      await page.getByRole("button", { name: defaultCopy.join.action, exact: true }).waitFor();
    },
  },
  {
    name: "join-code",
    path: "/join",
    act: async (page: Page) => {
      await arrive(page, "code");
      await page.getByRole("button", { name: defaultCopy.join.action, exact: true }).click();
      await page.getByLabel(defaultCopy.join.code).fill("4821 7730");
    },
  },
  {
    name: "join-waiting",
    path: "/join",
    act: async (page: Page) => {
      await arrive(page, "none");
      await page.getByRole("button", { name: defaultCopy.join.action, exact: true }).click();
      await page.getByText(defaultCopy.join.waiting).waitFor();
    },
  },
  {
    name: "join-expired",
    path: "/join",
    act: async (page: Page) => {
      await arrive(page, "over");
      await page.getByText(defaultCopy.join.over).waitFor();
    },
  },
  {
    name: "people-role-picker",
    path: "/settings/people/waiting",
    act: async (page: Page) => {
      await dress(page);
      await picker(page, "Fox Mulder").click();
      await page.getByRole("option", { name: "Operator" }).waitFor();
    },
  },
  {
    name: "people-role-given",
    path: "/settings/people/waiting",
    act: async (page: Page) => {
      await dress(page);
      await picker(page, "Fox Mulder").click();
      await page.getByRole("option", { name: "Operator" }).click();
      await page.getByText(words.give.done("Fox Mulder", "Operator")).waitFor();
    },
  },
  {
    name: "people-role-refused",
    path: "/settings/people",
    act: async (page: Page) => {
      await dress(page, "The workspace needs an admin. Make someone else an admin first.");
      await picker(page, "Cy Lund").click();
      await page.getByRole("option", { name: words.give.remove }).click();
      await page.getByRole("alert").waitFor();
    },
  },
];
