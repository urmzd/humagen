import { defaultCopy } from "@humagen/components";
import { BookmarkIcon, CodeIcon, FileIcon } from "@humagen/renderweb";
import type { ContextLoaded } from "../../../packages/client/src/generated/types.ts";
import type { MessageTrace, TraceNode } from "./api.ts";
import { agentShown } from "./branding.ts";
import { Pill, Reference } from "./cards.tsx";
import { Section, ShowMoreList } from "./SessionSections.tsx";
import { AgentMark } from "./ui.tsx";

const words = defaultCopy.sessionPanel.repositoryGuidance;

export type RunGuidance = ContextLoaded & Pick<TraceNode, "run" | "agent" | "started_at">;

/** The trace contains only runs the viewer can read. */
export function guidanceOf(trace: MessageTrace): RunGuidance[] {
  const guidance: RunGuidance[] = [];
  const visit = (node: TraceNode) => {
    if (node.repository_context) {
      guidance.push({
        ...node.repository_context,
        run: node.run,
        agent: node.agent,
        started_at: node.started_at,
      });
    }
    node.children?.forEach(visit);
  };
  trace.nodes.forEach(visit);
  return guidance;
}

export function commitOf(repository: string, ref: string): string | undefined {
  const parts = repository.split("/");
  if (
    parts.length === 2 &&
    parts.every((part) => /^[\w.-]+$/.test(part) && part !== "." && part !== "..") &&
    /^[a-f0-9]{40}$/i.test(ref)
  ) {
    return `https://github.com/${repository}/commit/${ref}`;
  }
}

export function filePath(path: string): string | undefined {
  const parts = path.split("/");
  if (parts.every((part) => part && part !== "." && part !== "..")) {
    return parts.map(encodeURIComponent).join("/");
  }
}

/** Show the file identities and statuses the runtime recorded for each run. */
export function RepositoryGuidance({ guidance }: { guidance: readonly RunGuidance[] }) {
  if (guidance.length === 0) return null;
  return (
    <Section label={words.title} testId="repository-guidance">
      <ShowMoreList items={guidance}>
        {(entry) => {
          const repository = entry.repository.replace(/^github\.com\//, "");
          const commit = commitOf(repository, entry.ref);
          const label = entry.ref ? words.ref(repository, entry.ref.slice(0, 7)) : repository;
          const files = entry.files;
          const offers = entry.offered_skills ?? [];
          return (
            <li
              key={entry.run}
              className="flex min-w-0 flex-col gap-1 border-aui-border px-2.5 py-2 [&+li]:border-t"
            >
              <div className="flex min-w-0 items-center gap-2 text-aui-xs text-aui-muted">
                <AgentMark name={entry.agent} size={16} />
                <span className="truncate">{agentShown(entry.agent)}</span>
              </div>
              <div className="flex min-w-0 items-center gap-2 pointer-coarse:min-h-11">
                <Reference kind="github" label={label} href={commit} title={entry.ref || label} />
                {files.length === 0 && offers.length === 0 && (
                  <Pill size="compact">{words.notSent}</Pill>
                )}
              </div>
              {files.length > 0 && (
                <ul className="flex min-w-0 flex-col gap-1">
                  <ShowMoreList items={files}>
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
                <div className="mt-1 flex min-w-0 flex-col gap-1">
                  <h4 className="text-aui-xs text-aui-muted">{words.offered}</h4>
                  <ul className="flex min-w-0 flex-wrap gap-1">
                    {offers.map((name) => (
                      <li key={name} className="flex min-w-0">
                        <Reference
                          kind="file"
                          mark={<BookmarkIcon size={12} aria-hidden />}
                          label={name}
                        />
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </li>
          );
        }}
      </ShowMoreList>
    </Section>
  );
}
