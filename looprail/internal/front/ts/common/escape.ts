// The one escape of text the pages write into their HTML.
namespace looprail.escape {
  const entities: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' };

  // esc is s as HTML text or a double-quoted attribute value: & < > and "
  // as their entities, and null and undefined as ''.
  export function esc(s: unknown): string {
    return String(s == null ? '' : s).replace(/[&<>"]/g, (c) => entities[c]);
  }
}
