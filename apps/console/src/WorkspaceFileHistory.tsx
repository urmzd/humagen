import { defaultCopy } from "@humagen/components";
import { Button } from "@humagen/renderweb/ui/button";
import { Input } from "@humagen/renderweb/ui/input";
import { useId, useState } from "react";
import { Empty } from "./ui.tsx";
import {
  type WorkspaceFileHistory as History,
  validWorkspacePath,
  type WorkspaceFileRestore,
  workspaceFiles,
} from "./workspace-files.ts";

const words = defaultCopy.workspaceFiles;
const pageSize = 25;

export function WorkspaceFileHistory({
  thread,
  initialPath,
  canRestore,
  onRestore,
}: {
  thread: string;
  initialPath: string;
  canRestore: (path: string) => boolean;
  onRestore: (file: WorkspaceFileRestore) => Promise<void>;
}) {
  const inputID = useId();
  const [path, setPath] = useState(initialPath);
  const [history, setHistory] = useState<History | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [more, setMore] = useState(false);
  const failed = (error: unknown) =>
    setProblem(error instanceof Error ? error.message : words.failed);

  const load = async (before = 0) => {
    const next = await workspaceFiles.history(thread, path.trim(), before, pageSize);
    setHistory((previous) =>
      before && previous
        ? { ...previous, versions: [...previous.versions, ...next.versions] }
        : next,
    );
    setMore(next.versions.length === pageSize);
  };
  const find = async (before = 0) => {
    setBusy(true);
    setProblem("");
    try {
      await load(before);
    } catch (error) {
      failed(error);
    } finally {
      setBusy(false);
    }
  };
  const restore = async (file: WorkspaceFileRestore) => {
    setBusy(true);
    setProblem("");
    try {
      await onRestore(file);
      await load();
    } catch (error) {
      failed(error);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-label={words.history} className="rounded-aui border border-aui-border p-3">
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          if (!busy && validWorkspacePath(path.trim())) void find();
        }}
      >
        <label htmlFor={inputID} className="min-w-0 flex-1 text-aui-xs">
          {words.path}
          <Input
            id={inputID}
            value={path}
            disabled={busy}
            placeholder={words.pathHint}
            className="mt-1"
            onChange={(event) => {
              setPath(event.target.value);
              setHistory(null);
              setProblem("");
              setMore(false);
            }}
          />
        </label>
        <Button type="submit" size="sm" disabled={busy || !validWorkspacePath(path.trim())}>
          {words.findVersions}
        </Button>
      </form>
      {problem && (
        <p role="alert" className="mt-2 text-aui-xs text-aui-bad">
          {problem}
        </p>
      )}
      <div aria-busy={busy}>
        {history && history.versions.length === 0 && <Empty inline title={words.noVersions} />}
        {history && history.versions.length > 0 && (
          <ul className="mt-2 divide-y divide-aui-border">
            {history.versions.map(({ version, at, revision }) => (
              <li
                key={version}
                className="flex flex-wrap items-center justify-between gap-2 py-1 text-aui-xs"
              >
                <span>
                  {words.versionAt(version)} ·{" "}
                  <time dateTime={at}>{new Date(at).toLocaleString()}</time>
                </span>
                {revision ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    aria-label={`${words.restoreVersion} ${words.versionAt(version)}`}
                    disabled={
                      busy ||
                      !canRestore(path.trim()) ||
                      (revision.hash === history.current.hash &&
                        revision.executable === history.current.executable)
                    }
                    onClick={() =>
                      void restore({
                        path: path.trim(),
                        version,
                        source: revision,
                        current: history.current,
                      })
                    }
                  >
                    {words.restoreVersion}
                  </Button>
                ) : (
                  <span className="text-aui-muted">{words.versionRemoved}</span>
                )}
              </li>
            ))}
          </ul>
        )}
        {more && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() => void find(history?.versions.at(-1)?.version)}
          >
            {words.olderVersions}
          </Button>
        )}
      </div>
    </section>
  );
}
