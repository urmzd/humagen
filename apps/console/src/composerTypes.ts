import type { QueueControls } from "@humagen/web";
import type { KeyboardEvent, ReactNode } from "react";
import type { Attached } from "./attachments.ts";
import type { ComposerShortcut } from "./commands.ts";
import type { TagOption, Typing } from "./tags.ts";
import type { VoiceNotes } from "./voice.ts";

/**
 * What to put in the box: text that replaces the draft or goes ahead of it,
 * or an agent's mention, written at the caret (the start of an empty draft)
 * as the `@` completion writes it, or taken out.
 */
export type ComposerSeed =
  | { text: string; mode?: "prepend" | "append"; files?: Attached[] }
  | { quote: { label: string; url: string; text?: string; agent?: string } }
  | { mention: string; remove?: boolean };

export type ComposerHints = (
  draft: string,
  focus: (replacement?: string) => void,
) =>
  | { content: ReactNode; onKeyDown: (e: KeyboardEvent<HTMLTextAreaElement>) => boolean }
  | undefined;

export interface ComposerProps {
  /** Whether + attaches files. Off for a bar whose message takes none. */
  attach?: boolean;
  /** The box's accessible name. */
  label?: string;
  /** A line the bar says about the draft as it stands, such as what a "!" command will do. */
  note?: ReactNode;
  /** Why the draft, with its file count, may not be sent; the bar says it. */
  hold?: (draft: string, files: number) => string | null;
  /**
   * Everything running in the session, whoever started it. While anything
   * runs the bar shows Stop, which stops all of
   * it; without this, only the reply to this person's last message counts.
   */
  stopAll?: {
    busy: boolean;
    pending: boolean;
    onStop: () => void;
    /** What it stops, in words: everything, then who. */
    label?: string;
  };
  /** A quiet row under the box: who answers, the approval mode, usage. */
  footer?: ReactNode;
  /** A queued message stays read-only until sent. Escape restores editing. */
  held?: boolean;
  onCancelHeld?: () => void;
  /** Return the transcript to the draft for review before sending. */
  voice?: VoiceNotes;
  /** Opens live voice, given the microphone to fall back to. */
  onLiveVoice?: (fallback?: () => void) => void;
  /** Text to start from, such as a question picked from a list. Each new object replaces what is typed. */
  seed?: ComposerSeed;
  placeholder: string;
  /** What the empty box says when nobody is mentioned. Left out, Home's words. */
  emptyText?: string;
  queue: QueueControls;
  /** Render queued messages here, or in the composer when absent. */
  queuePlace?: HTMLElement | null;
  autoFocus?: boolean;
  /** Called as the text changes, for anything that previews it. */
  onDraft?: (text: string) => void;
  /** Persist unsent text for this conversation in the current tab. */
  draftKey?: string;
  /** The person focuses, presses or writes (not autoFocus). */
  onEngage?: () => void;
  /** Controls beside the plus, such as where the conversation is filed. */
  leading?: ReactNode;
  /** An action beside the input, before Send and voice. */
  inputEnd?: ReactNode;
  /** The conversation already contains a posted message or run. */
  hasMessages?: boolean;
  /** Controls before the send or speak button. */
  trailing?: ReactNode;
  /**
   * Completion: what a message here can tag with `@`, the skills `/` offers as commands, and a call
   * each time the tag being typed changes, for options looked up as it is
   * typed.
   */
  tags?: {
    label: string;
    defaultAgent?: string;
    options: TagOption[];
    onQuery?: (typing: Typing) => void;
    /** The agents are still being read: the @ menu says so in a row of its own. */
    agentsLoading?: boolean;
  };
  /** Agents with an existing session that can be continued or started afresh. */
  sessionAgents?: string[];
  hints?: ComposerHints;
  /**
   * The + menu, in place of + attaching files at once: what it shows, given
   * a way to close it and to attach files, and where the conversation is
   * filed, shown as a text control in the bar. Ctrl+/ (Cmd+/) opens it. The
   * menu is given the draft as it stands, so a host that marks the draft's
   * mentions need not keep the draft itself and render again on every key.
   */
  plus?: {
    menu: (
      close: () => void,
      attach: () => void,
      leave: () => void,
      draft: string,
      pane: string | undefined,
      attachSaved: (file: Attached) => void,
    ) => ReactNode;
    shortcuts?: readonly ComposerShortcut[];
    chips?: ReactNode;
    /** Shortcuts into the same setup panes as +. */
    context?: readonly {
      pane: string;
      label: string;
      value: string;
      icon: ReactNode;
      desktopOnly?: boolean;
    }[];
  };
}
