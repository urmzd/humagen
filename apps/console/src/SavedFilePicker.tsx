import { defaultCopy } from "@humagen/components";
import { FileIcon } from "@humagen/renderweb";
import { useEffect, useState } from "react";
import { api } from "./api.ts";
import type { Attached } from "./attachments.ts";
import { type PaneMenuRow, paneMenuRow } from "./PaneMenu.tsx";
import { savedFiles } from "./savedFiles.ts";
import { button, Empty, Problem, SearchField, SkeletonRows, Tabs } from "./ui.tsx";

const words = defaultCopy.savedFiles;
type Scope = "mine" | "shared" | "project";

export function savedFilePickerRow(
  onChoose: (file: Attached) => void,
  project?: string,
): PaneMenuRow {
  return {
    id: "saved-file",
    label: words.attach,
    icon: <FileIcon size={16} className="text-aui-muted" />,
    pane: { title: words.attach, body: <SavedFilePicker onChoose={onChoose} project={project} /> },
  };
}

function SavedFilePicker({
  project,
  onChoose,
}: {
  project?: string;
  onChoose: (file: Attached) => void;
}) {
  const [scope, setScope] = useState<Scope>("mine");
  const [query, setQuery] = useState("");
  const [state, setState] = useState<{ scope: Scope; project?: string; files?: Attached[] }>();
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let live = true;
    const load = async (): Promise<Attached[]> => {
      if (scope === "shared") {
        const { shares } = await savedFiles.listShares(false);
        return shares.map((file) => ({
          id: file.id,
          name: file.file.split("/").at(-1) ?? file.file,
          text: "",
          saved: { share: file.id },
        }));
      }
      const at =
        scope === "project"
          ? { scope: "project-files" as const, project }
          : { scope: "my-files" as const };
      const tree = await api.memoryFiles(at);
      return (tree.entries ?? [])
        .filter((file) => file.size > 0)
        .map((file) => ({
          id: JSON.stringify([at, file.path, tree.version]),
          name: file.path.split("/").at(-1) ?? file.path,
          text: "",
          bytes: file.size,
          saved: { ...at, file: file.path, version: tree.version },
        }));
    };
    void load().then(
      (files) => {
        if (live) setState({ scope, project, files });
      },
      () => {
        if (live) setState({ scope, project });
      },
    );
    return () => {
      live = false;
    };
  }, [scope, project, retry]);
  const current = state?.scope === scope && state.project === project ? state : undefined;
  const matching = current?.files?.filter((file) =>
    (file.saved?.file ?? file.name).toLowerCase().includes(query.trim().toLowerCase()),
  );
  return (
    <div className="grid min-w-0 gap-2">
      <Tabs
        label={words.title}
        value={scope}
        tabs={[
          { id: "mine", label: words.mine },
          { id: "shared", label: words.shared },
          ...(project ? [{ id: "project" as const, label: words.project }] : []),
        ]}
        onChange={(next) => {
          setQuery("");
          setScope(next);
        }}
      />
      <p className="px-2 text-xs text-aui-muted">{words.attachNote}</p>
      <div className="px-1">
        <SearchField label={words.find} value={query} onChange={setQuery} />
      </div>
      {!current ? (
        <SkeletonRows count={3} />
      ) : !matching ? (
        <div className="grid gap-2 px-2">
          <Problem message={words.failed} />
          <button
            type="button"
            className={button}
            onClick={() => {
              setState(undefined);
              setRetry((n) => n + 1);
            }}
          >
            {words.retry}
          </button>
        </div>
      ) : matching.length === 0 ? (
        <div className="p-2">
          <Empty inline title={defaultCopy.memoryFiles.empty} />
        </div>
      ) : (
        <div className="max-h-52 overflow-y-auto">
          {matching.map((file) => (
            <button
              key={file.id}
              type="button"
              data-pane-item="choice"
              className={paneMenuRow}
              onClick={() => onChoose(file)}
            >
              <FileIcon size={16} className="shrink-0 text-aui-muted" />
              <span className="truncate">{file.saved?.file ?? file.name}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
