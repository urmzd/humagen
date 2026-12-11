import {
  Sheet,
  SheetBar,
  SheetBody,
  SheetDescription,
  SheetFooter,
  SheetPanel,
  SheetTitle,
} from "@humagen/renderweb/ui/sheet";
import { createContext, type ReactNode, type RefObject, useContext, useRef } from "react";

/** Whether what is drawn sits in a drawer, so its actions know where to stand. */
const InDrawer = createContext(false);

/**
 * The one drawer: a form or a picker opened from a page, beside it (DES-163).
 * It slides in from the right (220ms, ease-out; still under reduced motion),
 * heads itself with its title and Close, scrolls its body, keeps focus inside
 * while open, closes on Escape, and gives focus back to what opened it. A form
 * in it ends with `DrawerFooter`, which holds Cancel and the primary action on
 * the drawer's bottom edge.
 *
 * What it holds is kept on view while it slides away, and dropped once it
 * has gone, so a form starts fresh each time it opens. A panel that docks beside a conversation is the `Inspector`, not a drawer.
 */
export function Drawer({
  open,
  title,
  description,
  wide = false,
  returnFocus,
  onClose,
  children,
}: {
  open: boolean;
  title: string;
  /** Read by assistive technology when the drawer opens; not shown. */
  description?: string;
  /** For a picker that lists things side by side. */
  wide?: boolean;
  /**
   * Where focus goes on close, such as the button that opened the drawer
   * from a menu that has since closed, or a function that finds it then.
   * Without it, or when it is gone, focus goes back to what had it.
   */
  returnFocus?: RefObject<HTMLElement | null> | (() => HTMLElement | null | undefined);
  onClose: () => void;
  children: ReactNode;
}) {
  const shown = useRef({ title, children });
  if (open) shown.current = { title, children };
  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetPanel
        {...(description ? {} : { "aria-describedby": undefined })}
        className={wide ? "sm:max-w-xl" : undefined}
        onCloseAutoFocus={(event) => {
          const target = typeof returnFocus === "function" ? returnFocus() : returnFocus?.current;
          if (target?.isConnected) {
            event.preventDefault();
            target.focus();
          }
        }}
      >
        <SheetBar>
          <SheetTitle className="min-w-0 truncate text-aui-base">{shown.current.title}</SheetTitle>
          {description && <SheetDescription className="sr-only">{description}</SheetDescription>}
        </SheetBar>
        <SheetBody>
          <InDrawer.Provider value={true}>{shown.current.children}</InDrawer.Provider>
        </SheetBody>
      </SheetPanel>
    </Sheet>
  );
}

/**
 * A form's actions, at the right: Cancel, then the primary one. Put it last inside
 * the `<form>`, whose root is a flex column. In a drawer it stays on the
 * drawer's bottom edge while the fields scroll; a form that is also drawn
 * elsewhere, such as in a popover, gets the same actions as a plain row there.
 */
export function DrawerFooter({ children }: { children: ReactNode }) {
  return useContext(InDrawer) ? (
    <SheetFooter>{children}</SheetFooter>
  ) : (
    <div className="flex flex-wrap items-center justify-end gap-2">{children}</div>
  );
}
