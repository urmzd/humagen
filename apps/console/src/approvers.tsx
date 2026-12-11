import { TokenField } from "./TokenField.tsx";

/** The roles a workspace ships with, offered first when choosing who approves or answers. */
export const ROLES = [
  { value: "role:admin", label: "Admins" },
  { value: "role:manager", label: "Managers" },
  { value: "role:operator", label: "Operators" },
];

/**
 * Who may approve, answer or be told, in one field: roles from the list and
 * people found in the workspace's directory, each a chip. Both are kept in
 * the one list the spec holds, roles as `role:<name>` and people by sign-in
 * subject. Any other name the server takes is typed and kept as it is: a
 * role of the workspace's own (`role:viewer`) or someone as a host names
 * them (`slack:U1`).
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
  /** What choosing nobody means, such as "Anyone but the person who asked". */
  emptyRoles?: string;
  onChange: (next: string[]) => void;
}) {
  return (
    <TokenField
      label={label}
      value={value ?? []}
      options={ROLES.map((r) => ({ ...r, group: "Roles" }))}
      people
      free
      placeholder="Add a role or a person"
      empty={emptyRoles}
      disabled={disabled}
      onChange={onChange}
    />
  );
}
