// The brand was in these names once. A workspace keeps them until
// `humagenctl migrate builtin-names` moves its data.
const FORMER: Record<string, string> = {
  writer: "humagen-writer",
  analyst: "humagen-analyst",
  coder: "humagen-coder",
};

/** The name the workspace has a built-in agent under, or undefined when it has not got it. */
export const builtinAgent = (name: string, has: (name: string) => boolean): string | undefined =>
  [name, FORMER[name]].find((n) => n && has(n));
