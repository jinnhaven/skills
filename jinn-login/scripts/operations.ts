// Endpoint definitions stay in the public reference, shared with skill readers.
const reference = await Bun.file(new URL("../../references/api.md", import.meta.url)).text();
const block = reference.match(/```json\n([\s\S]*?)\n```/);
if (!block) throw new Error("The shared API reference has no operation map.");
export const operations: Record<string, { method: string; path: string }> = JSON.parse(block[1]!);

export function operation(name: string, parameters: Record<string, string> = {}) {
  const definition = operations[name];
  if (!definition) throw new Error(`Unknown operation: ${name}`);
  const remaining = { ...parameters };
  const pathname = definition.path.replace(/\{(\w+)\}/g, (_, key: string) => {
    if (!remaining[key]) throw new Error(`Missing parameter: ${key}`);
    const value = remaining[key]!;
    delete remaining[key];
    return encodeURIComponent(value);
  });
  const query = new URLSearchParams(remaining).toString();
  return { method: definition.method, path: pathname + (query ? `?${query}` : "") };
}
