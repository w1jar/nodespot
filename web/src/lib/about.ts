import { api } from './api';
import type { About } from './types';

let pending: Promise<About> | null = null;

/** GET /api/about, read once per page load (the version and platform do not change while the page is open); a failure is retried next time. */
export function loadAbout(): Promise<About> {
  pending ??= api.about().catch((e) => { pending = null; throw e; });
  return pending;
}
