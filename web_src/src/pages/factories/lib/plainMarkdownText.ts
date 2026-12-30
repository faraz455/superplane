/** Inline markdown reduced to its text, for a title or an aria label that cannot show formatted text. */
export function plainMarkdownText(value: string): string {
  return value
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/`([^`]+)`/g, "$1")
    .trim();
}
