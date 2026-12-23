import { defaultCopy } from "@humagen/components";
import { Button } from "@humagen/renderweb/ui/button";
import { Input } from "@humagen/renderweb/ui/input";
import { useState } from "react";
import { href } from "./route.ts";
import { type SavedSource, savedFiles } from "./savedFiles.ts";
import { Problem, textAction } from "./ui.tsx";

const words = defaultCopy.savedFiles;

export function SaveToMyFiles({
  name,
  source,
  disabled,
  onClose,
}: {
  name: string;
  source: SavedSource;
  disabled?: boolean;
  /** Chosen from a menu: it starts at the name to save under, and closes here. */
  onClose?: () => void;
}) {
  const [file, setFile] = useState<string | undefined>(onClose ? name : undefined);
  const [saved, setSaved] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async (dest: string) => {
    setProblem("");
    setBusy(true);
    try {
      await savedFiles.copy({ scope: "my-files" }, dest, source);
      setSaved(dest);
      setFile(undefined);
    } catch (error) {
      setProblem(error instanceof Error ? error.message : words.failed);
    } finally {
      setBusy(false);
    }
  };
  if (file === undefined) {
    return (
      <>
        {!onClose && (
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled}
            onClick={() => {
              setFile(name);
              setSaved("");
            }}
          >
            {words.save}
          </Button>
        )}
        {saved && (
          <a className={textAction} href={href({ page: "files", file: saved })}>
            {words.saved}
          </a>
        )}
      </>
    );
  }
  return (
    <form
      className="flex w-full flex-wrap items-center gap-2"
      onSubmit={(event) => {
        event.preventDefault();
        if (!busy && file.trim()) void save(file.trim());
      }}
    >
      <Input
        className="min-w-32 flex-1"
        aria-label={defaultCopy.memoryFiles.newPath}
        value={file}
        disabled={busy}
        onChange={(event) => setFile(event.target.value)}
      />
      <Button type="submit" size="sm" disabled={busy || !file.trim()}>
        {words.save}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        disabled={busy}
        onClick={() => {
          setFile(undefined);
          setProblem("");
          onClose?.();
        }}
      >
        {defaultCopy.memoryFiles.cancel}
      </Button>
      {problem && (
        <div className="w-full">
          <Problem message={problem} />
        </div>
      )}
    </form>
  );
}
