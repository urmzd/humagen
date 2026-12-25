import { expect, test } from "vitest";
import { defaultCopy } from "./copy.ts";

test("a thing has one name on screen: Files, Artifacts and Knowledge bases", () => {
  // The API and the code still say corpus, and an older address deliverables
  // (docs/architecture/vocabulary.md, DES-201). Nobody who uses the console reads either.
  const retired = /\b(?:corpus|corpora|deliverables?|knowledge sources?)\b/i;
  const said: string[] = [];
  const read = (value: unknown, path: string) => {
    if (typeof value === "string") {
      if (retired.test(value)) said.push(`${path}: ${value}`);
    } else if (typeof value === "function") {
      // The words around what it is given: each string and template in it.
      for (const [, text] of String(value).matchAll(/["`]((?:[^"`\\]|\\.)*)["`]/g))
        if (retired.test((text ?? "").replace(/\$\{[^}]*\}/g, ""))) said.push(`${path}: ${text}`);
    } else if (value && typeof value === "object")
      for (const [key, inner] of Object.entries(value)) read(inner, `${path}.${key}`);
  };
  read(defaultCopy, "copy");
  expect(said, "say Artifacts, Knowledge base or Source (DES-201)").toEqual([]);
});
