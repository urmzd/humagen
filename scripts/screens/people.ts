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

async function dress(page: Page, refusal?: string): Promise<void> {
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
