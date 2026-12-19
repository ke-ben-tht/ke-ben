export function cleanUsername(raw: string): string {
    const trimmed = raw.trim();
    return trimmed.startsWith('@') ? trimmed.slice(1).trim() : trimmed;
}
