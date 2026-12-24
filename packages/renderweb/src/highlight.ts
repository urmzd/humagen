import { startTransition, useEffect, useState } from "react";
import type { HighlighterCore } from "shiki/core";

/**
 * Syntax colour for code a person reads: a diff, a file, a block in an answer,
 * the lines a review cites. Shiki reads it with its JavaScript engine, as
 * shadcn/ui's Code Block does. The engine and each language are read on first
 * use, so a page with no code loads neither. Until they are read, for a
 * language that is not listed, and past the size bound, the code is plain: the
 * text and its layout are the same either way.
 *
 * The colours are the theme's `--aui-syntax-*` tokens, so light and dark need
 * no second pass. Nothing here runs the code.
 */

export interface Token {
  text: string;
  /** A `var(--aui-syntax-*)`; absent for plain text. */
  color?: string;
}

/** Code past either bound is drawn plain: colour is not worth the wait there. */
const MAX_CHARS = 200_000;
const MAX_LINES = 4000;
/** Lines read before the page may take a turn, so a long file never holds up typing. */
const SLICE_LINES = 10;
const SLICE_MS = 8;

// Named one by one: the bundler splits each into its own file, and only these ship.
const languages = {
  bash: () => import("shiki/langs/bash.mjs"),
  c: () => import("shiki/langs/c.mjs"),
  csharp: () => import("shiki/langs/csharp.mjs"),
  css: () => import("shiki/langs/css.mjs"),
  diff: () => import("shiki/langs/diff.mjs"),
  docker: () => import("shiki/langs/docker.mjs"),
  go: () => import("shiki/langs/go.mjs"),
  graphql: () => import("shiki/langs/graphql.mjs"),
  hcl: () => import("shiki/langs/hcl.mjs"),
  html: () => import("shiki/langs/html.mjs"),
  ini: () => import("shiki/langs/ini.mjs"),
  java: () => import("shiki/langs/java.mjs"),
  javascript: () => import("shiki/langs/javascript.mjs"),
  json: () => import("shiki/langs/json.mjs"),
  jsx: () => import("shiki/langs/jsx.mjs"),
  kotlin: () => import("shiki/langs/kotlin.mjs"),
  make: () => import("shiki/langs/make.mjs"),
  markdown: () => import("shiki/langs/markdown.mjs"),
  php: () => import("shiki/langs/php.mjs"),
  proto: () => import("shiki/langs/proto.mjs"),
  python: () => import("shiki/langs/python.mjs"),
  rust: () => import("shiki/langs/rust.mjs"),
  scss: () => import("shiki/langs/scss.mjs"),
  sql: () => import("shiki/langs/sql.mjs"),
  swift: () => import("shiki/langs/swift.mjs"),
  toml: () => import("shiki/langs/toml.mjs"),
  tsx: () => import("shiki/langs/tsx.mjs"),
  typescript: () => import("shiki/langs/typescript.mjs"),
  xml: () => import("shiki/langs/xml.mjs"),
  yaml: () => import("shiki/langs/yaml.mjs"),
};
export type Language = keyof typeof languages;

/** What a file's ending, or a fence's word, is short for. A language's own name needs no entry. */
const aliases: Record<string, Language> = {
  bazel: "python",
  cc: "c",
  cjs: "javascript",
  cpp: "c",
  cs: "csharp",
  cts: "typescript",
  dockerfile: "docker",
  gql: "graphql",
  h: "c",
  hpp: "c",
  htm: "html",
  js: "javascript",
  json5: "json",
  jsonc: "json",
  jsonl: "json",
  kt: "kotlin",
  makefile: "make",
  md: "markdown",
  mdx: "markdown",
  mjs: "javascript",
  mk: "make",
  mts: "typescript",
  patch: "diff",
  py: "python",
  rs: "rust",
  sh: "bash",
  shell: "bash",
  shellscript: "bash",
  svg: "xml",
  tf: "hcl",
  tfvars: "hcl",
  terraform: "hcl",
  ts: "typescript",
  yml: "yaml",
  zsh: "bash",
};

/** The language of a path, a file name or a fence's word, or undefined when it is drawn plain. */
export function languageOf(name: string | undefined): Language | undefined {
  const file = name?.split("/").pop()?.trim().toLowerCase() ?? "";
  const word = file.includes(".") ? (file.split(".").pop() ?? "") : file;
  if (Object.hasOwn(aliases, word)) return aliases[word];
  return Object.hasOwn(languages, word) ? (word as Language) : undefined;
}

const THEME = "humagen";
let engine: Promise<HighlighterCore> | undefined;
const read = new Map<Language, Promise<HighlighterCore>>();

function highlighter(language: Language): Promise<HighlighterCore> {
  let loaded = read.get(language);
  if (loaded) return loaded;
  engine ??= Promise.all([import("shiki/core"), import("shiki/engine/javascript")]).then(
    ([core, regex]) =>
      core.createHighlighterCore({
        themes: [core.createCssVariablesTheme({ name: THEME, variablePrefix: "--aui-syntax-" })],
        langs: [],
        // A pattern the engine cannot read is left out rather than failing the file.
        engine: regex.createJavaScriptRegexEngine({ forgiving: true }),
      }),
  );
  loaded = Promise.all([engine, languages[language]()]).then(async ([shiki, grammar]) => {
    await shiki.loadLanguage(grammar.default);
    return shiki;
  });
  read.set(language, loaded);
  // A file that did not arrive (offline, a new release) is asked for again next time.
  loaded.catch(() => {
    read.delete(language);
    engine = undefined;
  });
  return loaded;
}

const turn = () => new Promise<void>((done) => setTimeout(done, 0));

/**
 * The tokens of each line, whose texts joined are exactly the line. Read a few
 * lines at a time, giving the page a turn between them; undefined once `stopped`.
 */
export async function highlight(
  text: string,
  language: Language,
  stopped: () => boolean = () => false,
): Promise<Token[][] | undefined> {
  const shiki = await highlighter(language);
  const lines = text.split("\n");
  const out: Token[][] = [];
  let grammarState: ReturnType<HighlighterCore["getLastGrammarState"]> | undefined;
  let since = performance.now();
  for (let i = 0; i < lines.length; i += SLICE_LINES) {
    if (stopped()) return undefined;
    const tokens = shiki.codeToTokensBase(lines.slice(i, i + SLICE_LINES).join("\n"), {
      lang: language,
      theme: THEME,
      grammarState,
      // A minified line is left plain rather than read for seconds.
      tokenizeMaxLineLength: 2000,
    });
    grammarState = shiki.getLastGrammarState(tokens);
    for (const line of tokens)
      out.push(
        line.map(({ content, color }) =>
          color && !color.includes("foreground") ? { text: content, color } : { text: content },
        ),
      );
    if (performance.now() - since > SLICE_MS) {
      await turn();
      since = performance.now();
    }
  }
  return out;
}

export interface Highlighted {
  lines: string[];
  tokens: Token[][];
}

/**
 * The colours of a text named by its path or its fence's word, once read.
 * While the text grows, as an answer's code does, the lines already read keep
 * their colour (`lineTokens`) and the new ones are plain until the next pass.
 */
export function useHighlight(text: string, name: string | undefined): Highlighted | undefined {
  const language = languageOf(name);
  const [done, setDone] = useState<Highlighted & { language: Language }>();
  useEffect(() => {
    if (!language || !text || text.length > MAX_CHARS) return;
    const lines = text.split("\n");
    if (lines.length > MAX_LINES) return;
    let live = true;
    highlight(text, language, () => !live).then(
      (tokens) => {
        if (live && tokens) startTransition(() => setDone({ language, lines, tokens }));
      },
      // Plain code is the answer to a language that could not be read.
      () => {},
    );
    return () => {
      live = false;
    };
  }, [text, language]);
  return done && done.language === language ? done : undefined;
}

/** A line's tokens when the colours read are of this very line, else undefined. */
export function lineTokens(
  highlighted: Highlighted | undefined,
  index: number | undefined,
  text: string,
): Token[] | undefined {
  if (!highlighted || index === undefined || highlighted.lines[index] !== text) return undefined;
  return highlighted.tokens[index];
}
