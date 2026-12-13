// Invite links (ADR 0023 §2). An invite is a one-time `qmi_` token plus the address of the
// server's admin plane. It reaches the app in one of two shapes:
//
// - the app link from the landing page's "Open in Qmember" button:
//   `qmember-dev://join?server=<admin origin>&invite=<token>` (`qmember://` in production);
// - the landing page's own address, pasted into the Pair screen:
//   `http://<admin address>/invite/<token>`.
//
// Either way the server address goes through parseServerAddress, so the plain-HTTP rule
// (private hosts only, ADR 0023 §7) applies to invites exactly as to a typed address. The
// token is never logged and never shown.

import { parseServerAddress, type UrlPolicy } from './url';

const INVITE_TOKEN = /^qmi_[A-Za-z0-9_-]{43}$/;

export interface Invite {
  /** The admin plane's origin, as parseServerAddress returns it. */
  serverOrigin: string;
  /** `qmi_` + 43 base64url characters. */
  token: string;
}

export function isInviteToken(value: string): boolean {
  return INVITE_TOKEN.test(value);
}

/**
 * Reads an invite from an app link with the given scheme (`qmember-dev` or `qmember`), or
 * from a pasted landing-page address. Returns null for anything else, including a link
 * whose server address the plain-HTTP rule refuses.
 */
export function parseInviteLink(input: string, scheme: string, policy: UrlPolicy): Invite | null {
  const text = input.trim();
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return null;
  }
  try {
    if (url.protocol === `${scheme}:`) {
      // Custom schemes parse with the action as host (`join`) or as path (`//join` → host).
      const action = (url.hostname || url.pathname.replace(/^\/+/, '')).replace(/\/+$/, '');
      if (action !== 'join') return null;
      const server = url.searchParams.get('server');
      const token = url.searchParams.get('invite');
      if (server === null || token === null || !isInviteToken(token)) return null;
      return { serverOrigin: parseServerAddress(server, policy), token };
    }
    if (url.protocol === 'http:' || url.protocol === 'https:') {
      const m = /^\/invite\/([^/]+)\/?$/.exec(url.pathname);
      if (!m || url.search !== '' || url.hash !== '') return null;
      const token = decodeURIComponent(m[1]);
      if (!isInviteToken(token)) return null;
      return { serverOrigin: parseServerAddress(url.origin, policy), token };
    }
  } catch {
    // parseServerAddress refused the server address.
    return null;
  }
  return null;
}
