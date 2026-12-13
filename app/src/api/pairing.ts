// The typed pairing code (ADR 0015, api.md §3.2): 8 Crockford base32 characters, shown on
// the admin page as XXXX-XXXX. The server normalises it like a slug; the app does the same
// before sending, so obviously malformed input never reaches the server. (A malformed code
// doesn't use up one of the code's 5 attempts anyway, but the user gets faster feedback.)
// Never log a pairing code.

const CROCKFORD_8 = /^[0-9A-HJKMNP-TV-Z]{8}$/;

/**
 * Uppercase, remove hyphens and whitespace, map O to 0 and I, L to 1. Returns the
 * 8-symbol code, or `null` if the result isn't exactly 8 Crockford symbols (U included).
 */
export function normalisePairingCode(input: string): string | null {
  const normalised = input
    .toUpperCase()
    .replace(/[-\s]/g, '')
    .replace(/O/g, '0')
    .replace(/[IL]/g, '1');
  return CROCKFORD_8.test(normalised) ? normalised : null;
}

/** `ABCDEFGH` becomes `ABCD-EFGH`, the form the admin page shows. */
export function formatPairingCode(code: string): string {
  return code.length === 8 ? `${code.slice(0, 4)}-${code.slice(4)}` : code;
}
