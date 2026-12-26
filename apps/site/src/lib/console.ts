// The console's own pieces, rendered to static markup at build time: its
// icons (lucide geometry, 24px grid, 2px stroke), the Humagen mark, agent
// initials and button classes. Nothing here ships JavaScript to the page.
import { GitHubIcon, SlackIcon } from "@humagen/renderweb";
import {
  BellIcon,
  BotIcon,
  CodeIcon,
  CopyIcon,
  DatabaseIcon,
  ExternalLinkIcon,
  EyeIcon,
  EyeOffIcon,
  HistoryIcon,
  LayersIcon,
  MaximizeIcon,
  MessageIcon,
  PlayIcon,
  ScrollTextIcon,
  ServerIcon,
  ShieldIcon,
  UsersIcon,
  WrenchIcon,
  XIcon,
} from "@humagen/renderweb/icons";
import { cn } from "@humagen/renderweb/lib/utils";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import { agentInitials } from "@humagen/web/AgentOrb";
import { HumagenMark } from "@humagen/web/HumagenMark";
import { MarkIntro } from "@humagen/web/MarkIntro";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";

const icons = {
  bell: BellIcon,
  bot: BotIcon,
  code: CodeIcon,
  copy: CopyIcon,
  database: DatabaseIcon,
  external: ExternalLinkIcon,
  github: GitHubIcon,
  eye: EyeIcon,
  eyeOff: EyeOffIcon,
  history: HistoryIcon,
  layers: LayersIcon,
  maximize: MaximizeIcon,
  message: MessageIcon,
  play: PlayIcon,
  scroll: ScrollTextIcon,
  server: ServerIcon,
  shield: ShieldIcon,
  slack: SlackIcon,
  users: UsersIcon,
  wrench: WrenchIcon,
  close: XIcon,
};

export type IconName = keyof typeof icons;

export function icon(name: IconName, size = 16, className = ""): string {
  return renderToStaticMarkup(createElement(icons[name], { size, className }));
}

export function mark(size = 23): string {
  return renderToStaticMarkup(createElement(HumagenMark, { size }));
}

export function markIntro(): string {
  return renderToStaticMarkup(createElement(MarkIntro));
}

export { agentInitials };

/** The console's quieter action, beside the primary one. */
export const outlineButton = cn(buttonVariants({ size: "lg", variant: "outline" }), "site-btn");

/** The console's neutral primary action. */
export const primaryButton = cn(buttonVariants({ size: "lg" }), "site-btn");
