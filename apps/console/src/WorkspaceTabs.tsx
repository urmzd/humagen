import type { ReactNode, Ref } from "react";
import { href, type Route } from "./route.ts";
import {
  dropPointerFocus,
  InBar,
  pageColumn,
  tabItem,
  tabRule,
  tabStrip,
  useStrip,
} from "./ui.tsx";

type WorkspaceTabsProps = {
  label: string;
  items: { label: string; route: Route; active?: boolean; icon?: ReactNode }[];
  current: string;
  onGo: (route: Route) => void;
  actionsRef?: Ref<HTMLDivElement>;
};

export function WorkspaceTabs({ label, ...row }: WorkspaceTabsProps) {
  const strip = <WorkspaceTabRow {...row} />;
  return (
    <InBar phone={<nav aria-label={label}>{strip}</nav>}>
      <nav aria-label={label} className={`shrink-0 pt-8 ${pageColumn}`}>
        {strip}
      </nav>
    </InBar>
  );
}

function WorkspaceTabRow({ items, current, onGo, actionsRef }: Omit<WorkspaceTabsProps, "label">) {
  const ref = useStrip<HTMLDivElement>(current);
  return (
    <div className="relative flex min-w-0 items-center gap-x-2 md:gap-x-4">
      <span aria-hidden data-tab-rule className={tabRule} />
      <div ref={ref} className={`${tabStrip} min-w-0 flex-1`}>
        {items.map((item) => (
          <a
            key={item.label}
            href={href(item.route)}
            aria-current={
              (item.active ?? current.split("?")[0] === href(item.route).split("?")[0])
                ? "page"
                : undefined
            }
            onClick={(event) => {
              if (
                event.button === 0 &&
                !event.metaKey &&
                !event.ctrlKey &&
                !event.shiftKey &&
                !event.altKey
              ) {
                event.preventDefault();
                dropPointerFocus(event);
                onGo(item.route);
              }
            }}
            className={`${tabItem} max-w-full max-md:px-2`}
            title={item.label}
          >
            {item.icon}
            <span className="min-w-0 truncate">{item.label}</span>
          </a>
        ))}
      </div>
      {actionsRef && (
        <div
          ref={actionsRef}
          className="flex min-w-0 max-w-[65%] shrink-0 flex-wrap items-center justify-end gap-2 pb-1 empty:hidden"
        />
      )}
    </div>
  );
}
