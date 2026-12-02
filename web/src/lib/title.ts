/** The short host name: everything before the first dot, trimmed. */
export function shortHost(host: string | undefined | null): string {
  return (host ?? '').trim().split('.')[0];
}

/**
 * The browser tab title: "<CALLSIGN> · <host>" so tabs of several nodes tell apart.
 * Without a host it is "<CALLSIGN> · <Page>" (just "<CALLSIGN>" for an empty page);
 * without a callsign the short host stands alone; with neither, "nodespot".
 */
export function pageTitle(callsign: string | undefined | null, host: string | undefined | null = '', page = ''): string {
  const call = (callsign ?? '').trim().toUpperCase();
  const h = shortHost(host);
  if (h) return call ? `${call} · ${h}` : h;
  const who = call || 'nodespot';
  return page ? `${who} · ${page}` : who;
}
