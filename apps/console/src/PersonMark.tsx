// A person's mark, shared by a room's messages, the conversation header and People.
/**
 * A person's own photo when they uploaded one, else their initial in a
 * circle: who posted, never an empty circle and never an agent's mark.
 */
export function PersonMark({
  name,
  picture,
  size = 28,
}: {
  name: string;
  /** Where their own photo is served, as the directory gives it. */
  picture?: string | null;
  size?: number;
}) {
  if (picture) {
    return (
      <img
        src={picture}
        alt=""
        width={size}
        height={size}
        className="shrink-0 rounded-full object-cover"
        style={{ width: size, height: size }}
      />
    );
  }
  return (
    <span
      aria-hidden
      className="inline-flex shrink-0 items-center justify-center rounded-full bg-aui-hover font-medium text-aui-fg"
      style={{
        width: size,
        height: size,
        fontSize: Math.max(12, Math.round(size * 0.42)),
        lineHeight: 1,
      }}
    >
      {(name.trim()[0] ?? "?").toUpperCase()}
    </span>
  );
}
