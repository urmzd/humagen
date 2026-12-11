import { useState } from "react";
import { field, PickMany } from "./ui.tsx";

/** The roles a workspace ships with, offered first when choosing who approves or answers. */
export const ROLES = [
  { value: "role:admin", label: "Admins" },
  { value: "role:manager", label: "Managers" },
  { value: "role:operator", label: "Operators" },
];

const isRole = (v: string) => ROLES.some((r) => r.value === v);

/**
 * Who may approve or answer, as people choose them: roles picked from a
 * list, and people by their sign-in name, one per line. Both are kept in the
 * one list the spec holds, roles as `role:<name>`.
 */
export function ApproversField({
  label,
  value,
  disabled,
  emptyRoles,
  onChange,
}: {
  label: string;
  value?: string[];
  disabled?: boolean;
  /** What having no role chosen means, such as "Anyone but the person who asked". */
  emptyRoles?: string;
  onChange: (next: string[]) => void;
}) {
  const roles = (value ?? []).filter(isRole);
  const [people, setPeople] = useState((value ?? []).filter((v) => !isRole(v)).join("\n"));
  const named = (text: string) =>
    text
      .split(/[\n,]+/)
      .map((x) => x.trim())
      .filter(Boolean);
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <PickMany
        label={`${label}: roles`}
        add="Add Role"
        disabled={disabled}
        empty={emptyRoles ?? "No role chosen."}
        value={roles}
        options={ROLES}
        onChange={(next) => onChange([...next, ...named(people)])}
      />
      <label className="flex flex-col gap-1">
        <span className="text-aui-xs font-medium text-aui-muted">People, one per line</span>
        <textarea
          className={`${field} min-h-14 text-aui-sm`}
          spellCheck={false}
          disabled={disabled}
          value={people}
          placeholder="Sign-in names"
          onChange={(e) => {
            setPeople(e.target.value);
            onChange([...roles, ...named(e.target.value)]);
          }}
        />
      </label>
    </div>
  );
}
