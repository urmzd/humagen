import {
  BellIcon,
  BookmarkIcon,
  BotIcon,
  BrainIcon,
  CheckCircleIcon,
  ClipboardListIcon,
  CloudIcon,
  DatabaseIcon,
  EyeIcon,
  GaugeIcon,
  HandIcon,
  HistoryIcon,
  LayersIcon,
  LibraryIcon,
  ListChecksIcon,
  MailIcon,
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
  StickyNoteIcon,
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
  inbox: BellIcon,
  // The raised hand a session asks a person with (ApprovalToggle).
  approvals: HandIcon,
  projects: ProjectIcon,
  agents: BotIcon,
  automations: ZapIcon,
  files: LibraryIcon,
  assignments: ListChecksIcon,
  skills: BookmarkIcon,
  knowledge: DatabaseIcon,
  store: StoreIcon,
  profile: UserIcon,
  // How they reach a person, in settings; the bell is what arrived.
  notifications: MailIcon,
  appearance: PaletteIcon,
  memory: StickyNoteIcon,
  plugins: PlugIcon,
  setup: WrenchIcon,
  workspace: ServerIcon,
  branding: EyeIcon,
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
  customize: LayersIcon,
} satisfies Record<string, Glyph>;

export type PlaceId = keyof typeof PLACE_ICONS;

/** A place's glyph, or none for a place that has no id here. */
export function placeIcon(id: string): Glyph | undefined {
  return (PLACE_ICONS as Record<string, Glyph>)[id];
}
