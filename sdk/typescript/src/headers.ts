/** Return only X-Uniflot-* headers with stable casing. */
export function filterUniflotHeaders(
  headers: { forEach?: (cb: (value: string, key: string) => void) => void; entries?: () => IterableIterator<[string, string]> } | Record<string, string> | null | undefined,
): Record<string, string> {
  if (!headers) return {};

  const entries: Array<[string, string]> = [];
  if (typeof (headers as { forEach?: unknown }).forEach === "function") {
    (headers as { forEach: (cb: (value: string, key: string) => void) => void }).forEach(
      (value, key) => entries.push([key, value]),
    );
  } else if (typeof (headers as { entries?: unknown }).entries === "function") {
    entries.push(...Array.from((headers as { entries: () => IterableIterator<[string, string]> }).entries()));
  } else {
    entries.push(...Object.entries(headers as Record<string, string>));
  }

  const out: Record<string, string> = {};
  for (const [key, value] of entries) {
    const lower = key.toLowerCase();
    if (!lower.startsWith("x-uniflot-")) continue;
    const suffix = lower.slice("x-uniflot-".length);
    const canon =
      "X-Uniflot-" +
      suffix
        .split("-")
        .filter(Boolean)
        .map((seg) => seg.charAt(0).toUpperCase() + seg.slice(1))
        .join("-");
    out[canon] = value;
  }
  return out;
}
