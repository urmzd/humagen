// The console's own pieces, rendered to static markup at build time: its
// icons (lucide geometry, 24px grid, 2px stroke), the Humagen mark and its arrival, agent
// initials and button classes. Nothing here ships JavaScript to the page.
import {
  BotIcon,
  ChevronRightIcon,
  DatabaseIcon,
  ExternalLinkIcon,
  HistoryIcon,
  LayersIcon,
  MaximizeIcon,
  MessageIcon,
  ScrollTextIcon,
  ServerIcon,
  ShieldIcon,
  UsersIcon,
  WrenchIcon,
} from "@humagen/renderweb/icons";
import { cn } from "@humagen/renderweb/lib/utils";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import { agentInitials } from "@humagen/web/AgentOrb";
import { HumagenMark } from "@humagen/web/HumagenMark";
import { MarkIntro, markIntroRest } from "@humagen/web/MarkIntro";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";

const icons = {
  bot: BotIcon,
  chevron: ChevronRightIcon,
  database: DatabaseIcon,
  external: ExternalLinkIcon,
  history: HistoryIcon,
  layers: LayersIcon,
  maximize: MaximizeIcon,
  message: MessageIcon,
  scroll: ScrollTextIcon,
  server: ServerIcon,
  shield: ShieldIcon,
  users: UsersIcon,
  wrench: WrenchIcon,
};

export type IconName = keyof typeof icons;

export function icon(name: IconName, size = 16, className = ""): string {
  return renderToStaticMarkup(createElement(icons[name], { size, className }));
}

export function mark(size = 23): string {
  return renderToStaticMarkup(createElement(HumagenMark, { size }));
}

/**
 * The mark's whole act, the friendly intro the owner chose on 2026-12-02:
 * four cubes with eyes fly in, look at each other and blink, go once round
 * further apart, turn right round on the way down so their blank faces land,
 * and are the mark as their shadows fade. It is markup and a stylesheet, so it
 * ships no JavaScript. With less motion asked for it is the mark, still.
 */
export function markIntro(): string {
  return renderToStaticMarkup(createElement(MarkIntro));
}

/** When the act is over and the mark stands, in milliseconds: the name and headline are timed from it. */
export { markIntroRest };

export { agentInitials };

/** The console's neutral primary action. */
export const primaryButton = cn(buttonVariants({ size: "lg" }), "site-btn");

/** The console's everyday button (`button` in apps/console/src/ui.tsx). */
export const outlineButton = cn(buttonVariants({ variant: "outline", size: "lg" }), "site-btn");
