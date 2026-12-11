import {
  BellIcon,
  BookmarkIcon,
  BotIcon,
  BrainIcon,
  CheckCircleIcon,
  ClipboardListIcon,
  CloudIcon,
  DatabaseIcon,
  FileIcon,
  GaugeIcon,
  HandIcon,
  HistoryIcon,
  InboxIcon,
  ListChecksIcon,
  MegaphoneIcon,
  MicIcon,
  NetworkIcon,
  PaletteIcon,
  PauseIcon,
  PlugIcon,
  PlusIcon,
  ProjectIcon,
  ScrollTextIcon,
  SearchIcon,
  ServerIcon,
  SlidersIcon,
  StoreIcon,
  TrashIcon,
  UserIcon,
  UsersIcon,
  WrenchIcon,
  ZapIcon,
} from "@humagen/renderweb";
import type { ComponentType } from "react";

export type Glyph = ComponentType<{ size?: number; className?: string }>;

/**
 * One glyph per place (sidebar, the Agents hub's tabs, settings), by its id.
 * No two places share one or look alike, and each keeps the meaning it has
 * elsewhere: lightning Automations (DES-088), checklist an assignment,
 * bookmark a skill, cloud an environment.
 */
export const PLACE_ICONS = {
  new: PlusIcon,
  search: SearchIcon,
  sessions: HistoryIcon,
  alerts: BellIcon,
  // The raised hand a session asks a person with (ApprovalToggle).
  approvals: HandIcon,
  projects: ProjectIcon,
  agents: BotIcon,
  automations: ZapIcon,
  files: FileIcon,
  assignments: ListChecksIcon,
  skills: BookmarkIcon,
  knowledge: DatabaseIcon,
  store: StoreIcon,
  profile: UserIcon,
  notifications: InboxIcon,
  appearance: PaletteIcon,
  plugins: PlugIcon,
  setup: WrenchIcon,
  workspace: ServerIcon,
  // What the platform announces, and the agents that act on it (RFC 0021).
  events: MegaphoneIcon,
  providers: BrainIcon,
  images: CloudIcon,
  limits: GaugeIcon,
  voice: MicIcon,
  deletions: TrashIcon,
  apps: NetworkIcon,
  people: UsersIcon,
  usage: ClipboardListIcon,
  health: CheckCircleIcon,
  policies: SlidersIcon,
  audit: ScrollTextIcon,
  controls: PauseIcon,
} satisfies Record<string, Glyph>;

export type PlaceId = keyof typeof PLACE_ICONS;

/** A place's glyph, or none for a place that has no id here. */
export function placeIcon(id: string): Glyph | undefined {
  return (PLACE_ICONS as Record<string, Glyph>)[id];
}
