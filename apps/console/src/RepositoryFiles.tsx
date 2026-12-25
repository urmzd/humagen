import { defaultCopy } from "@humagen/components";
import { BookmarkIcon, CodeIcon, FileIcon } from "@humagen/renderweb";
import { agentShown } from "./branding.ts";
import { Pill, Reference } from "./cards.tsx";
import type { RunGuidance } from "./RepositoryGuidance.tsx";
import { ShowMoreList } from "./SessionSections.tsx";
import { AgentMark } from "./ui.tsx";

const words = defaultCopy.sessionPanel.repositoryGuidance;

function commitOf(repository: string, ref: string): string | undefined {
  const parts = repository.split("/");
  if (
    parts.length === 2 &&
    parts.every((part) => /^[\w.-]+$/.test(part) && part !== "." && part !== "..") &&
    /^[a-f0-9]{40}$/i.test(ref)
  ) {
    return `https://github.com/${repository}/commit/${ref}`;
  }
}

function filePath(path: string): string | undefined {
  const parts = path.split("/");
  if (parts.every((part) => part && part !== "." && part !== "..")) {
    return parts.map(encodeURIComponent).join("/");
  }
}

/**
 * Each repository read, newest first, by its name and commit. Runs that read
 * the same files of the same commit for the same agent are one row.
 */
export function guidanceRows(
  guidance: readonly RunGuidance[],
): { entry: RunGuidance; label: string }[] {
  const seen = new Set<string>();
  return guidance.flatMap((entry) => {
    const same = JSON.stringify([
      entry.repository,
      entry.ref,
      entry.agent,
      entry.files,
      entry.offered_skills ?? [],
    ]);
    if (seen.has(same)) return [];
    seen.add(same);
    return { entry, label: labelOf(entry) };
  });
}

const nameOf = (entry: RunGuidance) => entry.repository.replace(/^github\.com\//, "");
const labelOf = (entry: RunGuidance) =>
  entry.ref ? words.ref(nameOf(entry), entry.ref.slice(0, 7)) : nameOf(entry);

/**
 * What one run was given from a repository: the files, by the identities and
 * statuses the runtime recorded, and the skills it was offered. Their words
 * stay in the repository, so each opens there.
 */
export function GuidanceDetail({ entry }: { entry: RunGuidance }) {
  const repository = nameOf(entry);
  const commit = commitOf(repository, entry.ref);
  const label = labelOf(entry);
  const files = entry.files;
  const offers = entry.offered_skills ?? [];
  return (
    <div
      data-testid="repository-guidance"
      className="aui-scroll flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-6 pb-6 max-sm:px-5"
    >
      <div className="flex min-w-0 flex-col items-start gap-1">
        <Reference kind="github" label={label} href={commit} title={entry.ref || label} />
        <p className="flex items-center gap-2 text-aui-muted text-aui-xs">
          <AgentMark name={entry.agent} size={16} />
          {defaultCopy.instructionsWindow.readBy(agentShown(entry.agent))}
        </p>
      </div>
      {files.length === 0 && offers.length === 0 && (
        <span>
          <Pill size="compact">{words.notSent}</Pill>
        </span>
      )}
      {files.length > 0 && (
        <ul className="flex min-w-0 flex-col gap-1">
          <ShowMoreList items={files} shown={10}>
            {(file) => {
              const path = filePath(file.path);
              const Mark = file.format.includes("skill")
                ? BookmarkIcon
                : file.format.includes("rule")
                  ? CodeIcon
                  : FileIcon;
              const hint = [file.format, file.hash].filter(Boolean).join(" · ");
              const link =
                commit && path
                  ? `https://github.com/${repository}/blob/${entry.ref}/${path}`
                  : undefined;
              return (
                <li
                  key={file.path}
                  className="flex min-w-0 items-center gap-2 pointer-coarse:min-h-11"
                >
                  <Reference
                    kind="file"
                    mark={<Mark size={12} aria-hidden />}
                    label={file.path || file.format || words.source}
                    title={hint || undefined}
                    href={link}
                  />
                  {file.status === "cut" && (
                    <Pill size="compact" tone="warn">
                      {words.cut}
                    </Pill>
                  )}
                  {file.status === "skipped" && <Pill size="compact">{words.notSent}</Pill>}
                </li>
              );
            }}
          </ShowMoreList>
        </ul>
      )}
      {offers.length > 0 && (
        <div className="flex min-w-0 flex-col gap-1">
          <h4 className="text-aui-muted text-aui-xs">{words.offered}</h4>
          <ul className="flex min-w-0 flex-wrap gap-1">
            {offers.map((name) => (
              <li key={name} className="flex min-w-0">
                <Reference kind="file" mark={<BookmarkIcon size={12} aria-hidden />} label={name} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
