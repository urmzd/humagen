/** A file's name, cut before its type so that is always read. */
export function FileName({ title, className = "" }: { title: string; className?: string }) {
  const at = title.lastIndexOf(".");
  const cut = at > 0 && title.length - at <= 6 ? at : 0;
  if (!cut)
    return (
      <span className={`truncate ${className}`} title={title}>
        {title}
      </span>
    );
  return (
    <span className={`flex min-w-0 ${className}`} title={title}>
      {/* Read whole, since two parts side by side are read as two words. */}
      <span className="sr-only">{title}</span>
      <span aria-hidden="true" className="truncate">
        {title.slice(0, cut)}
      </span>
      <span aria-hidden="true" className="shrink-0">
        {title.slice(cut)}
      </span>
    </span>
  );
}
