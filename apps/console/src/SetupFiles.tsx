import { defaultCopy } from "@humagen/components";
import { FileIcon, UploadIcon, XIcon } from "@humagen/renderweb";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import { SetupGroup, SetupItem } from "./SetupScreen.tsx";
import { button } from "./ui.tsx";

const words = defaultCopy.projects.page.files;

/** Files on a guide's screen: those kept, those chosen to add on Continue, then the button that chooses. */
export function SetupFiles({
  kept = [],
  chosen,
  saving,
  onChoose,
  onLeaveOut,
}: {
  /** The names of those there already. */
  kept?: string[];
  chosen: File[];
  saving: boolean;
  onChoose: (files: File[]) => void;
  onLeaveOut: (file: File) => void;
}) {
  const mark = <FileIcon size={20} className="text-aui-muted" />;
  return (
    <>
      {kept.length + chosen.length > 0 && (
        <SetupGroup>
          {kept.map((name) => (
            <SetupItem key={name} name={name} mark={mark} />
          ))}
          {chosen.map((f) => (
            <SetupItem
              key={f.name}
              name={f.name}
              mark={mark}
              control={
                <button
                  type="button"
                  aria-label={words.leaveOut(f.name)}
                  title={words.leaveOut(f.name)}
                  disabled={saving}
                  className={`${buttonVariants({ variant: "ghost", size: "icon-sm" })} -my-1 -mr-2 text-aui-muted pointer-coarse:-mr-3.5`}
                  onClick={() => onLeaveOut(f)}
                >
                  <XIcon />
                </button>
              }
            />
          ))}
        </SetupGroup>
      )}
      <label
        className={`${button} w-full cursor-pointer focus-within:outline-2 focus-within:outline-aui-accent`}
      >
        <UploadIcon />
        {words.choose}
        <input
          type="file"
          multiple
          className="sr-only"
          disabled={saving}
          onChange={(event) => {
            onChoose([...(event.currentTarget.files ?? [])]);
            event.currentTarget.value = "";
          }}
        />
      </label>
    </>
  );
}
