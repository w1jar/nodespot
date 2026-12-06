// Pure helpers of the DMR+ static talkgroups: DMR+ has no API, so the node keeps the list in the mode's settings and sends it in the login.
import { isDMRPlus } from './modes.ts';
import type { ModeInfo } from './types.ts';

/** The highest talkgroup number. */
export const DMR_MAX_GROUP = 16777215;

/** The lock of a row shows on the DMR+ mode. */
export const dmrStaticAvailable = (info: Pick<ModeInfo, 'name'> | undefined): boolean => isDMRPlus(info?.name);

/** A duplex hat gives each static its own slot; otherwise every static is on TS2 and the UI shows no slot. */
export const dmrDuplex = (info: Pick<ModeInfo, 'staticsDuplex'> | undefined): boolean => !!info?.staticsDuplex;

/** The slot a static is kept on: the given one on a duplex hat, else TS2. */
export const dmrSlot = (duplex: boolean, slot: number | undefined): 1 | 2 => (duplex && slot === 1 ? 1 : 2);
