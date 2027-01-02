/** `linux`: a Linux user of the machine, not nodespot's own account. */
export interface User { id: number; username: string; linux: boolean }
/** An AllStar node list entry (favorites and calls of the AllStar mode). */
export interface NodeInfo { node: string; callsign: string; description: string; location: string }
/** One EchoLink station from GET /api/echolink/search. */
export interface EchoStation { node: number; callsign: string; location?: string; status?: string; kind: 'user' | 'link' | 'repeater' | 'conference' }
/** GET /api/echolink/search: loaded is false while EchoLink is not logged in (results is then empty). */
export interface EchoSearch { loaded: boolean; updated?: string; error?: string; results: EchoStation[] }
/** One dev build of GET /api/updates/dev (an on-demand build of any branch, found by commit hash). */
export interface DevBuild { commit: string; branch: string; subject: string; notes: string; date: string; version: string; archs: string[] }
export interface DevInfo { build: DevBuild; installed: string; newer: boolean }
export interface UpdateInfo {
  available: boolean; reason: string | null; applyReason: string | null; channel: 'stable' | 'beta'; installed: string; candidate: string; upgradable: boolean;
  job: 'idle' | 'running' | 'succeeded' | 'failed' | 'noop'; jobLog: string; notes: string | null; checked: string | null;
  /** Operating system (apt) updates; absent when the server cannot offer them. */
  os?: OSUpdates;
}
export interface OSPackage { name: string; from: string; to: string; origin?: string; security: boolean }
export interface OSUpdates {
  available: boolean; reason: string | null; checkedAt: string | null; checking: boolean; error: string | null;
  packages: OSPackage[]; keptBack: string[]; rebootRequired: boolean; rebootPkgs: string[];
  job: 'idle' | 'running' | 'succeeded' | 'failed' | 'noop'; jobLog: string;
  /** Non-fatal notes of the last check (e.g. a package repository could not be refreshed). */ warnings?: string[];
}
/** Admin-only SSE event "updates": counts only. */
export interface UpdatesBadge { nodespot: boolean; nodespotVersion: string; os: number; security: number; reboot: boolean; later: boolean }

// ---- The node: one radio, one active mode (GET /api/node, SSE "node").

/** The state of a mode's link. */
export type ModeState = 'idle' | 'starting' | 'ready' | 'connecting' | 'connected' | 'error';
/** incoming: the far node linked to us (ASL); never saved or redialed. */
export interface Target { id: string; name?: string; host?: string; port?: number; slot?: number; private?: boolean; incoming?: boolean;
  /** An incoming phone app or Web Transceiver connection; id and name are its callsign. */
  app?: boolean }
export interface Talker { callsign?: string; name?: string; place?: string; country?: string; cc?: string; id?: number; target?: string; since: string; via?: string; slot?: number }
export interface Registration {
  registered: boolean; ready: boolean; publicIp?: string; dnsOk: boolean;
  lastAttempt?: string; lastSuccess?: string; since?: string; lastError?: string; httpStatus?: number;
}
/**
 * Counters of the current AllStar or EchoLink link, for diagnosing audio problems. proto "echolink": rxVoiceFull is the audio
 * packets received, txVoice the packets sent, late the duplicate or late packets dropped, parseErrors the undecodable ones,
 * dropped the frames the node did not take in time, txErrors the packets the network refused.
 */
export interface LinkStats {
  proto?: string;
  /** What an AllStar link sends: "opus" (48 kHz) or "ulaw". */
  codec?: string;
  rxVoiceFull: number; rxVoiceMini: number; txVoice: number; vnakSent: number; vnakRecv: number;
  retransmits: number; parseErrors: number; dropped: number; gaps: number; late?: number; txErrors?: number;
}
/** An incoming ASL link the node turned down (reason: the rule; busy: answered busy). */
/** A refused incoming link. app: a phone app or the Web Transceiver (node is empty); callsign once AllStarLink confirmed it. */
export interface Refused { node: string; name?: string; app?: boolean; callsign?: string; addr?: string; at: string; reason: string; busy?: boolean }
/** The listener for incoming ASL links (only when "Accept incoming connections" is on). */
export interface Inbound { listening: boolean; port: number; reason?: string; lastRefused?: Refused }
/** One timeslot of the hat in Split: the mode running on it (absent: empty). Not to be confused with SlotStatus, a talkgroup slot of one mode. */
export interface HatSlot { slot: number; active?: string; since?: string; mode?: ModeStatus }
/** A node that hung up on or refused our outgoing AllStar link shortly after our ASL registration started (it may not know us yet). Times are ISO; `until` is registered + 10 min. */
export interface RefusedOut { node: string; cause?: string; at: string; registered: string; until: string }
/** A DMR call hang: the talkgroup that still has the channel after a call, its timeslot (when known) and when it ends (RFC3339). The status is not pushed each second: count down from `until`. */
export interface Hang { tg: number; slot?: number; until: string }
export interface ModeStatus {
  mode: string; title: string; active: boolean; state: ModeState; target?: Target; since?: string;
  detail?: string; error?: string; /** A remark that is not an error, such as a call the mode did not pass on and why. */ note?: string; talker?: Talker; registration?: Registration; refusedOut?: RefusedOut; link?: LinkStats; links?: string[];
  /** The call hang of a DMR mode with statics while nothing is tuned (with a tune per slot, in `slots`). */
  hang?: Hang;
  /** IPSC3: the tuned dynamic talkgroups whose link on the server is down (timed out with no voice, or taken by another talkgroup). The tune is kept:
   * a key-up on it, or tuning it again, links it again. `slot` is the timeslot, 0 for the mode's default one. */
  linkDown?: { slot: number; tg: number }[];
  /** IPSC3: the tuned dynamic talkgroups linked on the server (`slot` as in `linkDown`): `until` (RFC 3339) is when the link drops with no more voice on it,
   * absent while a call holds it; `seconds` is the whole window a voice gives it. */
  linkUp?: { slot: number; tg: number; until?: string; seconds: number }[];
  inbound?: Inbound;
  /** D-Star REF: the link is up but the reflector lets the node listen only (push-to-talk is refused). */
  receiveOnly?: boolean;
  /** The echo test's last level report. */
  levels?: EchoReport;
  /** A DMR mode that holds a talkgroup per slot (duplex hat, Timeslots Both): both slots, ordered by slot. `target` is the one tuned last. */
  slots?: SlotStatus[];
  /** Every current talker, one per slot, when more than one talks at once (ordered by slot); `talker` is the one that started last. */
  talkers?: Talker[];
}
/** One slot of a mode that holds a talkgroup per slot. No target: the slot is not linked. state is the mode's state for a linked slot, else ready (or starting). */
export interface SlotStatus { slot: number; target?: Target; state: ModeState; detail?: string; talker?: Talker; hang?: Hang }
/** The level report of one echo test recording. Warnings are "clipping" and "too quiet". */
export interface EchoReport {
  at: string; frames: number; durationMs: number; peakDb: number; rmsDb: number; voicedFrames: number; clipped: number; warnings?: string[];
  /** ITU-T P.56 active speech level, dBov (-90 for none), and the share of the recording that was speech (0 to 1). */
  p56Db?: number; p56Activity?: number;
}
/** The AGC targets in effect for the active mode's audio path (levels of GET /api/radio/input). */
export interface AudioLevels {
  /** "vocoder" (DMR networks, YSF, NXDN, P25, M17, D-Star), "analog" (AllStar, no mode) or "echolink". */
  path: 'vocoder' | 'analog' | 'echolink';
  /** Radio to network and network to radio, dBFS. */
  rxTargetDb: number; txTargetDb: number;
  /** The target is the old one set on the Levels page, used in every mode; the level offset is not applied. */
  rxOverride: boolean; txOverride: boolean;
}
/** The live radio RX input level (GET /api/radio/input; also radio.level of the node status). */
export interface InputLevel { peakDb: number; rmsDb: number; cos: boolean; lastRx?: RxSummary; levels?: AudioLevels; hat?: HatLevel }
/** One judged DMR transmission on a hat (at least minSpeechSec of speech): P.56 level, and how far from the target (positive is louder). */
export interface HatResult { at: string; p56Db: number; speechSec: number; deltaDb: number; verdict: 'ok' | 'hot' | 'quiet' | string }
/** The radio level check of a hat (input level, hat). History is newest first; vocoder is "down" while the software AMBE vocoder is not answering. */
/** What the takes of the guided test's Talk step came to: the radio's level (dBov, before the outgoing level), its difference to the target, and the outgoing level that fixes it. */
export interface HatOutResult { levelDb: number; diffDb: number; suggestDb: number; tooFar: boolean; targetDb: number; message: string }

export interface HatLevel {
  /** The radio level check's fixed P.56 target for your own transmissions (dBov, -38). It never follows levelerTargetDb. */
  targetDb: number;
  /** The leveler's target loudness for incoming network calls (mmdvm.levelerTargetDb, dBov, -44 to -30). Absent on an older node (-38). */
  levelerTargetDb?: number;
  /** Play sample: whether the sample plays now, why it cannot play (absent when it can) and why the last one did not play. */
  samplePlaying?: boolean; sampleBlocker?: TuneBlocker; sampleError?: string;
  /** For comparison only: the median P.56 level (dBov) of the last calls from other stations on DMR networks, and how many calls it covers (0 calls: no median). It drives no advice or gain. */
  othersDb: number; othersCalls: number;
  /** The DMR leveler is on (mmdvm.levelerOn). */
  levelerOn: boolean;
  /** The software vocoder was missing or not answering at the last check: the leveler is off whatever levelerOn says. */
  vocoderMissing?: boolean;
  /** The outgoing level now (mmdvm.outLevelDb), dB. Absent on an older node (0). */
  outLevelDb?: number;
  /** The level of your own transmissions on the target scale (dBov, as your radio sends them, before the outgoing level), and the outgoing level that would bring it to the target (-12 to +6 dB, 0.5 steps). Both absent until three of your calls are calibrated. */
  ownDb?: number; outSuggestDb?: number;
  /** The leveler remembers each station's level (mmdvm.levelerMemoryOn) and how many stations it remembers now. Absent on an older node. */
  memoryOn?: boolean; memoryStations?: number;
  okDb: number; minSpeechSec: number; vocoder?: string; history: HatResult[]; trend?: string;
  /** The last call the leveler did not level because the vocoder failed or the meter fell behind. Absent until one happens, after the next leveled call, and 10 minutes after it. */
  levelerError?: HatLevelError }
/** A call the leveler did not level: when it ended, its slot, who sent it (a DMR ID, an NXDN ID or a YSF callsign; may be empty) and why. */
export interface HatLevelError { at: string; slot: number; src?: string; reason: string }
/** The level summary of the last local transmission (at least half a second of speech), as the node measured it before the AGC. */
export interface RxSummary {
  at: string; durationMs: number;
  /** Where the transmission came from: "dmr" for a radio on a hat (empty for the analog input). */
  source?: string;
  /** Loudest input sample, dBFS. */
  peakDb: number;
  /** Input speech RMS (gate open), dBFS. */
  speechDb: number;
  /** Mean AGC gain over the speech, dB (0 with the AGC off). */
  agcGainDb: number;
  /** Speech RMS after the AGC, dBFS. */
  outDb: number;
  /** The AGC sat at its maximum gain for most of the speech. */
  agcAtMax: boolean;
  /** Input samples at full scale. */
  clipped: number;
  /** ITU-T P.56 active speech level of the input, dBov (-90 for none), and the share of the transmission that was speech (0 to 1). */
  p56Db?: number; p56Activity?: number;
  /** The P.56 level after the AGC (what is sent on), dBov. */
  p56OutDb?: number;
}
/** The guided Audio Tune test (GET/POST/DELETE /api/radio/tune, POST /api/radio/tune/step and /apply). */
export type TuneState = 'idle' | 'taking' | 'measuring' | 'results' | 'reference' | 'summary' | 'applied' | 'aborted' | 'failed';
export interface TuneBlocker { code: 'no-radio' | 'no-mode' | 'linked' | 'busy' | string; message: string }
export interface TuneTake { n: number; usable: boolean; reason?: 'short' | 'clipped' | 'quiet'; message: string; p56Db: number; peakDb: number; speechSec: number }
export interface TuneRow {
  codec: string; modes: string[]; path: string; available: boolean; note?: string; agc: boolean;
  targetDb: number; sentDb: number; sentPeakDb: number; diffDb: number; codecShiftDb: number; trimDb: number; expectedDb: number;
}
export interface TuneSettings { rxLevelDb: number; txLevelDb: number; levelTrimDb?: Record<string, number>; rxAgcTargetDb: number; txAgcTargetDb: number; levelTunedAt?: string }
export interface TunePath { codec: string; modes: string[] }
export interface TuneStatus {
  state: TuneState; reason?: string; blocker?: TuneBlocker;
  take: number; takesNeeded: number; recording: boolean; speechSec: number; minSpeechSec: number; takes: TuneTake[] | null;
  offMic?: boolean; spreadDb?: number; inDb: number; inPeakDb: number;
  rows?: TuneRow[];
  playing?: string; playback?: 'hear' | 'reference';
  refAgc: boolean; refPaths?: TunePath[]; refAnswers: number; refComfortable: boolean; refNextStepDb: number;
  current?: TuneSettings; suggested?: TuneSettings; clearsRxOverride?: boolean; clearsTxOverride?: boolean;
  previous?: TuneSettings; undone?: boolean;
  /** The guided test of a hat (the same steps): refEdge is "loudest" or "quietest" when the last answer could not move the
   * setting, playError why the last sample did not play, and the hat settings in place of current, suggested and previous.
   * The takes are the radio's calls as the hat received them; hatOut is what they came to (from Results on). parrot says the node is
   * on the Parrot for Talk, and notice what the person should know about it. */
  hat?: boolean; refEdge?: 'loudest' | 'quietest'; playError?: string;
  hatCurrent?: HatTuneSettings; hatSuggested?: HatTuneSettings; hatPrevious?: HatTuneSettings;
  hatOut?: HatOutResult; parrot?: boolean; notice?: string;
}
/** The settings the guided test of a hat changes: the leveler's target loudness (dBov), the Radio volume (dB, 0 or less) and the outgoing level (dB). */
export interface HatTuneSettings { levelerTargetDb: number; voiceLevelDb: number; outLevelDb: number }
export interface TuneAction { action: 'play' | 'stop' | 'next' | 'redo' | 'reference' | 'answer' | 'undo'; codec?: string; verdict?: 'comfortable' | 'quiet' | 'loud' }
/** /api/voice/record: the voice recorder. */
export interface VoiceRec { on: boolean; until?: string; calls: number; bytes: number; maxBytes: number; note?: string; pending?: number; files: string[] }
/** /api/dstar/record: the D-Star test recorder (test only, to be removed before 1.8.0). */
export interface DStarRec { on: boolean; until?: string; calls: number; bytes: number; maxBytes: number; note?: string; files: string[] }
/** GET/POST/DELETE /api/radio/autoset: the receive auto-set. */
export interface AutosetStatus {
  state: 'idle' | 'waiting' | 'measuring' | 'done' | 'failed';
  error?: string;
  /** The run turned the input down and measures once more. */
  again?: boolean;
  result?: { step: number; steps: number; db: number | null; speechDb: number; peakDb: number; estimated?: boolean; boostOff?: boolean };
}
/** A mode running in the background (connected and tuned, not the active mode): its talker while a call is on it. */
export interface BackgroundMode { mode: string; state: string; talker?: Talker; target?: Target; slots?: SlotStatus[] }

/** The AMBE vocoder as the node runs it: the software one (kind empty) or a DVSI AMBE-3000 chip on a USB stick or an AMBEserver. */
export interface NodeVocoder {
  /** "none": the settings give timeslot 1 none, but timeslot 2 (second) has one. */
  kind?: '' | 'usb' | 'server' | 'none'; where?: string;
  /** From the chip after its reset (AMBE3000R) and its firmware version. */
  chip?: string; version?: string;
  /** The chip is not answering. */
  down?: boolean;
  /** The chip's one channel follows the conversation: pinned to this timeslot (1 or 2) until pinnedUntil, or until released. */
  pinnedSlot?: number; pinnedUntil?: string;
  /** The owner never installs a vocoder: the install prompts stay hidden. */
  noVocoder?: boolean;
  /** Timeslot 2's encoder, when each timeslot has its own (the fields above are then timeslot 1's). */
  second?: { kind?: '' | 'usb' | 'server' | 'none'; where?: string; chip?: string; version?: string; down?: boolean };
  /** Calls on both timeslots are coded at the same time (Split, a duplex hat): a second vocoder is of use. */
  twoSlots?: boolean;
  /** The timeslots (0: no timeslot) whose calls a real chip codes right now, a stick here or on another computer: not the software. */
  chipOn?: number[];
  /** The node has no vocoder: this computer has none, or "none" is chosen (then noVocoder is set too). */
  none?: boolean;
}
/** This machine's AMBE server (GET /api/ambe). An encoder is the software one or a USB stick; `port` is its UDP port. */
export interface AmbeEncoder {
  name: string; type: 'software' | 'stick'; port: number;
  /** Sticks: the serial port (or "auto"), the speed (0 or absent: found out), and a port per channel. */
  device?: string; baud?: number; more?: number[];
  /** Clients see the real name of an AMBE3000F; without it they are told AMBE3000R. */
  ownName?: boolean;
}
export interface AmbeSettings { /** Seconds. */ idle: number; encoders: AmbeEncoder[] }
export interface AmbeEncoderStatus {
  name: string; channel: number; channels: number; port: number; software: boolean; ready: boolean; problem: string; device: string; chip: string;
  client: string; since: number; quiet: number; inUse: boolean; rate: string; refused: boolean; encoded: number; decoded: number;
}
export interface AmbeDevice { path: string; name: string; stick: boolean }
export interface AmbeStatus {
  /** False while the AMBE server cannot be reached; only ambeOnly and uses are there then. */
  running: boolean; ambeOnly: boolean;
  /** What the node uses serial ports for, by path: no stick can be there. */
  uses: Record<string, string>;
  version?: string; uptime?: number; settings?: AmbeSettings; encoders?: AmbeEncoderStatus[] | null; dropped?: number;
  /** The software vocoder is installed. */
  software?: boolean;
  devices?: AmbeDevice[] | null; mayFind?: boolean; log?: { time: number; text: string }[];
}
export interface NodeJSON {
  callsign?: string; started: string;
  vocoder?: NodeVocoder;
  /** This machine is only an AMBE server: the node is turned off. */
  ambeOnly?: boolean;
  /** The modes running in the background; absent when none (always in Split). */
  background?: BackgroundMode[];
  /** Only in the answer of POST /api/disconnect: a remark on the disconnect (BrandMeister would not remove a static talkgroup). */
  notice?: string;
  radio: {
    present: boolean; ptt: boolean; cos: boolean; rxActive?: boolean; /** The local transmission goes nowhere: nothing is linked (analog radios and YSF hats). */ rxNotLinked?: boolean; rxLocked?: boolean; txLocked?: boolean;
    /** Network frames thrown away because a local station had the receiver or the transmit timeout had locked the
     * network out; restarts when the active mode changes. */
    netDropped?: number;
    /** The preset in use and the interface found (chip name, USB id). */
    preset?: string; hatMode?: string;
    /** A DMR hat with two timeslots. */
    duplex?: boolean;
    /** A DMR, YSF or NXDN hat while the software vocoder is missing or not answering: digital voice cannot be decoded (Listen shows a warning). */
    vocoderMissing?: boolean;
    /** "mmdvm" when the node runs an MMDVM hat (present is then false), and the hat's state. With the hat, ptt is on while a
     * network call goes out over it and cos while it receives an RF call. */
    kind?: 'mmdvm'; modem?: 'ready' | 'starting' | 'not responding' | 'not found'; chip?: string; usbId?: string; product?: string; detected?: boolean; sa818?: boolean;
    level?: InputLevel;
    /** A guided audio test is running (transmissions are not passed on). */
    tuneRunning?: boolean;
    /** The summary of the last local transmission, kept until the next. */
    lastRx?: RxSummary;
    /** True while the test tone (POST /api/radio/tone) is keyed. */
    testTone?: boolean;
    /** True when a radio with a receive level control has not been tuned (or the reminder dismissed) for this hardware. */
    needsTuning?: boolean;
    /** "hot" or "quiet" when the last few DMR transmissions on a hat were all off by more than 3 dB. */
    hatTrend?: string;
    /** The quality of the RF call the hat is receiving now (DMR); present only during the call, updated about once a second. */
    rfQuality?: RFQuality;
  };
  /** The active mode ("" or absent when the node is idle) and its status. */
  active?: string; since?: string; mode?: ModeStatus; registration?: Registration; refusedOut?: RefusedOut;
  /** True when each timeslot of the hat runs its own mode (Settings > Radio, Timeslots: Split). `slots` then holds TS1 and TS2; `active`, `since` and `mode` above mirror TS2. */
  split?: boolean; slots?: HatSlot[];
  /** The last echo test report, when one was recorded. */
  echoTest?: EchoReport;
  id: { enabled: boolean; owed: boolean; due?: string; last?: string; why?: string; kind?: 'cw-hat' };
  configured: boolean;
  /** False while the node daemon cannot be reached; `error` says why. */
  running: boolean; error?: string;
  /** True until the station has a callsign: the first-run setup opens. */
  setupNeeded: boolean;
}

/** list: several lines of free text (a list of node numbers). */
export type FieldKind = 'text' | 'number' | 'password' | 'bool' | 'select' | 'list';
export interface ModeField {
  key: string; label: string; kind: FieldKind; required?: boolean; secret?: boolean;
  default?: string; options?: string[]; /** Text to show for an option, by its stored value. */ optionLabels?: Record<string, string>; help?: string; advanced?: boolean;
  /** The station value this field falls back to when left empty: "callsign", "dmrId" or "nxdnId". A required field with one is optional when the station has that value. */
  stationDefault?: 'callsign' | 'dmrId' | 'nxdnId';
  /** Appended to the station value shown as the placeholder (EchoLink uses "-L" after the callsign). */
  stationSuffix?: string;
  /** The key of a select field whose chosen option, ending in a suffix in parentheses ("Repeater (-R)"), replaces stationSuffix. */
  stationSuffixFrom?: string;
  /** A text field the UI offers a host list picker for: "bm" (BrandMeister masters), "dmr-other" (the DMR+ masters: other Homebrew masters, no IPSC3 server)
   * or "ipsc3-masters" (the IPSC3 servers, for an IPSC3 connection). The saved value stays plain text. */
  hostList?: 'bm' | 'dmr-other' | 'ipsc3-masters';
  /** Matters only when an MMDVM hat is fitted (ModeInfo.hat): the form hides it otherwise. */
  hatOnly?: boolean;
  /** Kept by the node and shown by its own card (the BrandMeister API key): the settings form leaves it out. */
  managed?: boolean;
  /** A write-only secret (the Beacon password): the form shows "Password set" with Replace and Clear instead of an input. */
  writeOnly?: boolean;
  /** The key of a bool field: this field is shown only while that one is on. "key=value": shown only while that field has that value. */
  showIf?: string;
}
/** `clear` lists secret keys to delete from the saved settings (a save with only `clear` changes nothing else). */
export interface ModeSettings { values?: Record<string, string>; favorites?: Target[]; reflectors?: Target[]; clear?: string[] }
/** One mode of GET /api/modes. */
/** A DMR+ static talkgroup on a slot. */
export interface DMRStatic { slot: number; group: number }

export interface ModeInfo {
  name: string; title: string; targetLabel?: string; targetHelp?: string; needsHost?: boolean;
  /** The mode's voice is AMBE: it needs the software AMBE vocoder (see Vocoder). */
  needsAmbe?: boolean;
  /** The mode is marked Experimental (none is now). */
  experimental?: boolean;
  /** The BrandMeister mode's connection: "homebrew" or the other one. Only the BrandMeister mode has it. */
  connection?: string;
  /** The kind of mode: "dmr" for every DMR+ connection, else the name itself. */
  base?: string;
  /** Set for a DMR+ connection (title is its name). Absent for every built-in mode. master is the preset ID of the IPSC3 server it logs in to
   * (absent for any other master): a node has one connection per IPSC3 server. */
  conn?: { name: string; preset?: string; hosts?: string[]; master?: string };
  fields?: ModeField[]; settings?: ModeSettings; secretsSet?: Record<string, boolean>;
  /** Ready to use: every required value is set on the mode or comes from the station. The echo test is always ready. */
  configured: boolean;
  /** Keys of the required fields that have no value and no station fallback. */
  missing?: string[];
  /** Non-blocking remarks on the saved settings, such as DMR on a BrandMeister master with no MMDVM hat. */
  warnings?: string[];
  /** An MMDVM hat is fitted: the fields marked hatOnly apply. */
  hat?: boolean;
  /** How the hat's radio reaches this mode, after the hat's name: "DMR, repacked" (the same voice frames in other calls), "DMR, via vocoder" for ASL and EchoLink, "DMR, transcoded" (two vocoders: P25 and M17; on a P25 hat the DMR networks, YSF, NXDN and M17). For the Parrot: the hat's name ("YSF"). Absent when the mode carries the radio's own calls or cannot take them. */
  radio?: string;
  /** The quality warning for a transcoded mode (the call passes two vocoders); with `radio` absent, that the hat does not transmit the mode (D-Star). Absent otherwise. */
  radioWarning?: string;
  /** True when the radio on the hat needs the software AMBE vocoder to use this mode (needsAmbe is set too). */
  hatVocoder?: boolean;
  /** The mode has saved settings of its own. */
  saved?: boolean;
  /** [1, 2] when the mode runs on both slots of the hat (BrandMeister over Homebrew, TGIF and other Homebrew DMR networks on a duplex hat): a target then has a timeslot. [n] when Timeslots limits it to one slot. Absent for any other connection. */
  slots?: number[];
  /** The slot a target gets when it names none: the one last used on the mode, else 2. Only with `slots`. */
  slot?: number;
  /** DMR+ only: the static talkgroups (sent in the login OPTIONS), each on its slot; all on TS2 unless `staticsDuplex`. */
  statics?: DMRStatic[];
  /** DMR+ only: a duplex hat gives each static its own slot (TS1 or TS2); false: one slot, no picker. */
  staticsDuplex?: boolean;
  /** The target the mode reconnects to when it becomes active (kept after an explicit disconnect, which only stops the automatic reconnect). */
  last?: Target;
  /** The remembered talkgroup of each slot (ordered TS1, TS2; `last` is one of them) of a mode that holds a talkgroup per slot, kept after a disconnect. An old tune may have only `last`. */
  lastSlots?: Target[];
  /** The operator disconnected the mode on purpose: `last`/`lastSlots` stay for display and Reconnect, but starting the mode links nothing. */
  unlinked?: boolean;
  /** The slots of `lastSlots` the operator unlinked while the other stayed linked: not come back to on start. */
  offSlots?: number[];
  /** In Split: the timeslot (1 or 2) the mode runs on; absent when it is on neither. */
  onSlot?: number;
  active: boolean; status?: ModeStatus; error?: string;
  /** The mode runs in the background: it stays connected and tuned while another mode is active (its calls raise talker events and reach Last heard, but no audio). */
  background?: boolean;
}

/** A user-defined DMR+ connection: id is "dmr" (the first) or "dmr:" and a short ID; it never changes with the name. */
export interface Connection { id: string; name: string; preset?: string }
/** GET /api/connections/presets: a starting point for a new connection. */
/** GET /api/connections/presets: kind is the Add mode entry it belongs to ("dmrplus", "freestar" or "ipsc3"). */
export interface ConnectionPreset { id: string; kind?: 'dmrplus' | 'freestar' | 'ipsc3'; name: string; hosts?: string[]; hostList?: string; port?: number }

/** GET /api/vocoder and POST /api/vocoder/install. */
export interface Vocoder {
  installed: boolean; active: boolean; needed: string[]; supported: boolean; reason?: string;
  /** The install job: absent when none ran, else running, done or failed. */
  job?: 'running' | 'done' | 'failed'; jobLog?: string;
  /** RFC3339: when the install job started. */
  jobStarted?: string;
}

/** GET and PUT /api/station. */
/** station.id: the station ID sent on the radio. Unset or 0 is the node's default. Unknown keys survive a save. */
export interface StationId {
  enabled?: boolean; intervalS?: number; tailWindowS?: number; endQuietS?: number;
  wpm?: number; pitchHz?: number; levelDb?: number; voiceFile?: string;
  [key: string]: unknown;
}
/** station.advanced: timers and AGC. Unset or 0 is the node's default. Unknown keys (such as `md380`, and others) survive a save. */
export interface StationAdvanced {
  /** The vocoder: absent or "" this machine's AMBE server ("usb" from old versions means the same), "server" another one (ambeServer, port 2460 by
   * default; ambePort2 for timeslot 2, absent: both timeslots share the one encoder). ambeLocal is the UDP port of the vocoder of this machine to use,
   * absent: the first. "none" uses none at all. vocoder2 is timeslot 2's own choice (ambeLocal2: its port on this machine), absent: the next one, or with "server" that at
   * ambeServer2 (another server) or ambePort2; "none" is none for timeslot 2, and vocoder "none" with a vocoder2 "local" or "server" none for timeslot 1 (these from 1.9.7).
   * ambeDevice and ambeBaud are from old versions. noVocoder (old versions: "none" says it now) hides the install prompts. */
  vocoder?: '' | 'usb' | 'server' | 'none'; ambeDevice?: string; ambeBaud?: number; ambeServer?: string; ambePort2?: number; noVocoder?: boolean;
  ambeLocal?: number; vocoder2?: '' | 'same' | 'local' | 'server' | 'none'; ambeLocal2?: number; ambeServer2?: string;
  hangMs?: number; txTimeoutS?: number;
  /** AGC: radioAgc is radio to network, modeAgc network to radio; both on by default. Targets -40 to -6 dBFS; when set, used in every mode, unset the node picks by mode. */
  modeAgc?: boolean; radioAgc?: boolean; rxAgcTargetDb?: number; txAgcTargetDb?: number; agcMaxDb?: number;
  /** Static gain, -20 to 20 dB: radio to network and network to radio. 0 or unset is none. */
  rxGainDb?: number; txGainDb?: number;
  /** Level offsets, -6 to 6 dB: your radio on the network and the network on your radio. 0 or unset is none. */
  rxLevelDb?: number; txLevelDb?: number;
  /** Per-codec corrections, -6 to 6 dB, keyed ambe, imbe, codec2, gsm, ulaw; and when the guided test last applied (RFC 3339). */
  levelTrimDb?: Record<string, number>; levelTunedAt?: string;
  /** flatAudio: software pre- and de-emphasis, the two-way radio curve (6 dB per octave); use it when the radio's own
   * emphasis is off (data port, discriminator, SA818 with its emphasis off). flatAudio unset is automatic: on for an SA818 whose
   * own emphasis is off, otherwise off. plFilter unset is automatic: on, unless the radio is an SA818. */
  flatAudio?: boolean; plFilter?: boolean;
  /** wideAudio: the USB sound device (preset uri) has no radio behind it: it runs at 48 kHz, the node never keys its PTT line and leaves out flatAudio and plFilter. */
  wideAudio?: boolean;
  /** listenEmphasis: brighter Listen (the two-way radio pre-emphasis) on an MMDVM hat or with no radio, Listen in the browser only; unset is on. */
  listenEmphasis?: boolean;
  /** Carrier debounce before a receive counts (0 to 1000 ms) and extra hang time (0 to 2000 ms). */
  rxOnDelayMs?: number; txOffDelayMs?: number;
  /** Key-up delay: network audio waits this long after PTT (0 to 1000 ms); unset is 500, 0 is off. */
  txOnDelayMs?: number;
  [key: string]: unknown;
}
export interface Station {
  callsign?: string;
  /** Optional digital IDs of the station (DMR 1 to 16777215, NXDN 1 to 65535); unset or 0 is none. Modes use them when their own ID is empty. */
  dmrId?: number; nxdnId?: number;
  /** Source ID of a bridged caller with no DMR ID: "station" (the station DMR ID) or "zero" (0). */
  fallbackId?: 'station' | 'zero';
  /** The station ESSID shared by every DMR mode ("01" to "99"; empty is the plain DMR ID), whatever the Timeslots. */
  essid?: string;
  /** One mode at a time: a mode switched away from stops (no background modes). Unset is the board's default: true on a 32-bit board, false elsewhere; GET /api/station fills it in. */
  singleMode?: boolean;
  radio: {
    frequencyMHz?: number; tone?: string; squelch?: number; narrow?: boolean;
    /** The highest sound of an Opus call an SA818 or K4H818 transmits: 5000, 5500 or 6000 Hz; unset is the usual audio. Not with narrow on an SA818. */
    fmAudioHz?: number;
    rxVolume?: number; txVolume?: number;
    /** "", "shari-usb", "shari-pihat", "sa818", "k4h818-usb", "k4h818-pihat", "uri", "mmdvm" or "none" ("shari" is the old name of shari-usb); empty is automatic. The settings below override the preset's; unset keeps the preset's. */
    preset?: string;
    /** The MMDVM modem, used with the mmdvm preset. */
    mmdvm?: MMDVMConfig;
    pttGpio?: number; pttActiveLow?: boolean; cosSource?: string; cosActiveLow?: boolean;
    ctcssSource?: string; ctcssActiveLow?: boolean; sa818?: boolean;
    /** The SA818's serial port: "auto" (or empty), "usb", "uart" (the Pi's serial port) or a /dev path. */
    sa818Port?: string;
    /** Microphone boost of the sound chip, when it has the control. */
    rxBoost?: boolean;
    /** The SA818's filter flags, written to the module only by Program. Unset flags take the defaults: emphasis off, high-pass and low-pass on. */
    sa818Filter?: Sa818Filter;
    /** The SA818's volume, 1 to 8; unset is 8. Written with the other module values when the channel or a module value changes. */
    sa818Volume?: number;
    /** The SA818's tail tone: true opens it, false closes it; unset sends nothing and leaves the module as it is. */
    sa818Tail?: boolean;
    /** The K4H818 module of the K4H818 radio board presets. */
    k4h818?: K4H818Config;
  };
  id: StationId;
  advanced: StationAdvanced;
  /** The I2C display, see DisplayConfig. */
  display?: DisplayConfig;
  active?: { mode: string; target?: Target };
  /** In Split: the mode saved for TS1 (`active` is TS2). */
  activeTs1?: { mode: string; target?: Target };
}
/** The MMDVM modem settings (station.radio.mmdvm). Unset values take the defaults: /dev/serial0 at 115200, duplex on, RF power 100, color code 1, TX invert on, levels 50, transmit off. Frequencies in Hz. txInvert, rxLevel and txLevel are set in node.json only; the form keeps them. */
export interface MMDVMConfig {
  device?: string; baud?: number; duplex?: boolean;
  /** Split timeslots on a duplex DMR hat: a different mode on each slot. Unset: Duplex (one mode on both). */
  split?: boolean;
  rxFreqHz?: number; txFreqHz?: number;
  rfPower?: number; colorCode?: number; resetGpio?: number;
  /** Set by a restore: the hat does not transmit until the radio settings are saved. The form never sends it, so a save from the Channel card clears it. */
  txHold?: boolean;
  txInvert?: boolean; rxLevel?: number; txLevel?: number;
  /** The mode the hat runs: "dmr" (default), "ysf", "nxdn", "p25" or "dstar", which needs experimentalModes. */
  hatMode?: string; experimentalModes?: boolean;
  /** P25 network access code (0 to 4095, default 659) and NXDN radio access number (0 to 63, default 0). */
  p25Nac?: number; nxdnRan?: number;
  /** The receive offset in Hz of each hat mode (unset: 0). */
  dmrRxOffsetHz?: number; ysfRxOffsetHz?: number; nxdnRxOffsetHz?: number; p25RxOffsetHz?: number; dstarRxOffsetHz?: number;
  /** DMR receive level of the hat in dB, -24 to 0 (default 0: network calls are sent as received). Applied live, at once, mid-call included. */
  voiceLevelDb?: number;
  /** The DMR leveler: evens out the network calls sent to the hat (unset: on; false turns it off). Applied live, from the next call. */
  levelerOn?: boolean;
  /** The leveler remembers each station's level and levels a known station from its first frame (unset: on; false turns it off). Applied live, from the next call. */
  levelerMemoryOn?: boolean;
  /** The leveler's target loudness in dBov, -44 to -30 in 1 dB steps (unset: -38). Higher makes the radio louder and limits loud stations harder. Applied live. */
  levelerTargetDb?: number;
  /** Shifts your own DMR, YSF and NXDN transmissions by a fixed amount, in dB, -12 to +6 in 0.5 steps (default 0: untouched). Transcoded modes are not changed. Applied live, from the next transmission. */
  outLevelDb?: number;
  /** The gap between back-to-back calls on a slot in ms, 0 to 2000 in steps of 50 (unset: 300). Applied live. */
  callGapMs?: number;
  /** How long the radio takes to play the audio it receives in ms, 0 to 3000 in steps of 50 (unset: 500): Now calling follows the air by this much. Applied live. */
  radioDelayMs?: number;
  /** The modem sends the station callsign in Morse (CW ID) within the station ID interval after the hat transmits, in a quiet moment, and at the end of activity (unset: off). Applied live. */
  cwId?: boolean;
  /** The CW ID tone's level in percent, 0 to 100 (unset: 50). Part of the modem's settings: a change reopens the modem. */
  cwIdLevel?: number;
}
export interface ModemFlags { raw: number; tx: boolean; rxOverflow: boolean; txOverflow: boolean; adcOverflow: boolean; dacOverflow: boolean; lockout: boolean; carrierDetect: boolean }
export interface RXTunePoint { offsetHz: number; ber: number; bursts: number; deaf?: boolean }
export interface RXTuneResult { offsetHz: number; loHz: number; hiHz: number; bestHz: number; bestBer: number; edge?: boolean; flat?: boolean }
/** GET/POST /api/radio/modem/rxtune: the receive tuner. ber is a fraction (0.012 = 1.2 %). */
export interface RXTune {
  active: boolean; unavailable?: string;
  /** The hat mode being tuned (or the one Start would tune): the offset is saved for it only. spanHz: the search runs from -spanHz to spanHz. */
  mode?: string; spanHz?: number;
  state?: 'opening' | 'listening' | 'measuring' | 'waiting' | 'done' | 'failed';
  /** Set while the tuner checks the handheld after nothing was decoded at this offset (too far off). */
  undecodedHz?: number;
  offsetHz: number; savedHz: number; rxFreqHz?: number; colorCode: number; p25Nac?: number; measured: number; planned: number;
  points?: RXTunePoint[]; liveBer?: number; keyed: boolean; result?: RXTuneResult; error?: string;
  /** RFC3339: the tuning mode ends by itself (discarded) at this time. */
  until?: string;
}
/** GET /api/radio/modem: the MMDVM modem. It never carries the modem's unique ID. */
export interface ModemInfo {
  /** True while the node runs the receive tuner instead of the modem (running is false then). */
  tuning?: boolean;
  configured: boolean; running: boolean; connected: boolean; device: string; baud: number; detectOnly: boolean;
  protocol?: number; description?: string; board?: string; firmware?: string; buildDate?: string;
  duplexCapable: boolean; duplex: boolean; modes?: string[]; state?: string;
  flags: ModemFlags; rxOverflows: number; txOverflows: number; space: [number, number];
  lastStatus?: string; reopens: number; naks: number; lastError?: string;
  /** True when a receive frequency is set and the node listens (simplex, slot 2). */
  receive?: boolean;
  /** True when the node sends network calls over the hat (callsign, DMR ID and frequencies set, RF power above 0, no restore hold). */
  transmit?: boolean;
  /** Why it does not: "nofreq", "nocallsign", "nodmrid", "restore" or "power0". */
  txOff?: string;
  /** Transmit is paused after a restore until the radio settings are saved. */
  txHold?: boolean;
  /** "detect", "configured", "listening" or "receiving"; absent when the modem is not running. */
  rxState?: 'detect' | 'configured' | 'listening' | 'receiving';
  rxCall?: ModemCall;
  /** The last RF call the modem finished, with its end and quality. */
  lastRxCall?: ModemCall;
  /** Plain-words remarks for the operator. */
  notes?: string[];
}
/** The received quality of an RF call: bursts counted, and the bit error rate and the share of lost bursts as fractions (0.008 is 0.8 %). */
export interface RFQuality { bursts: number; ber: number; loss: number }
/** The call being received from RF, or the last one finished (end and quality are set then). */
export interface ModemCall { slot: number; src: number; dst: number; private?: boolean; since: string; end?: string; quality?: RFQuality }
export interface RFUnit { name: string; present: boolean; active: boolean; enabled: boolean; disabled: boolean; error?: string }
/** POST /api/radio/prepare. */
export interface RFPrepareResult { model: string; changes: string[]; units: RFUnit[]; rebootNeeded: boolean; reasons?: string[] }
/** GET /api/radio/device-check: the hat's serial port. */
export interface RFDeviceCheck {
  model: string; pi: boolean; device: string; linkTarget?: string; exists: boolean; owner?: string; group?: string; mode?: string;
  nodeAccess: boolean; uartEnabled: boolean; btDisabled: boolean; consoleOnUart: boolean; consoleRunning: boolean;
  rebootNeeded: boolean; problems?: string[];
  /** The display's I2C bus; absent when the helper cannot check it. */
  i2c?: I2CDeviceCheck;
  /** The way to a Nextion screen, when one is set up. */
  nextion?: NextionCheck;
}
/** The display's I2C bus (part of the device check). `found` is true when something answers at `address`. */
export interface I2CDeviceCheck {
  model: string; pi: boolean; device: string; exists: boolean; owner?: string; group?: string; mode?: string;
  nodeAccess: boolean; configEnabled: boolean; address: string; found: boolean; rebootNeeded: boolean; problems?: string[];
}
/** POST /api/display/prepare: what turning the I2C bus on changed. */
export interface I2CPrepareResult { model: string; changes: string[]; rebootNeeded: boolean; reasons?: string[] }
/** A Nextion serial screen (station.display.nextion). Unset values take the defaults: 9600 baud, standard layout, brightness 50, idle brightness 20, clock on. The port has no default. */
export interface NextionConfig {
  /** "modem" (the MMDVM hat's own port, through the modem driver) or a serial device such as /dev/ttyAMA0. */
  port?: string;
  baud?: number;
  /** "standard" (G4KLX), "l2", "l3", "l3hs" (L3 at 115200 baud whatever `baud` says) or "n5nzz": the layout flashed on the screen. */
  layout?: string;
  /** 0 to 100: during a call, and while idle. */
  brightness?: number; idleBrightness?: number;
  /** 1 to 600 (default 20): how long "Listening" stays after a call. */
  hangSeconds?: number;
  clock?: boolean;
  /** Where each mode's calls go on the screen, keyed by mode (dstar, dmr, ysf, p25, nxdn, m17, allstar, echolink, other). A mode absent here uses the default; a row is taken whole. */
  pages?: Record<string, NextionPage>;
}
/** One mode's page on a Nextion screen: the page name and the text boxes (t0, t1, ...) for each field. Empty means the page has no such box. The TS1 boxes (…1) are DMR's alone. */
export interface NextionPage {
  page: string; caller: string; callsign?: string; name?: string; first?: string; place?: string;
  city?: string; state?: string; country?: string; countryCode?: string; dest?: string; tgName?: string; mode?: string;
  alias?: string; caller1?: string; callsign1?: string; name1?: string; first1?: string; place1?: string;
  city1?: string; state1?: string; country1?: string; countryCode1?: string; dest1?: string; tgName1?: string; alias1?: string;
}
/** The display (station.display): the small I2C OLED or a Nextion screen. Unset values take the defaults: off, an OLED, ssd1306, bus 1, address 0x3c, medium brightness, no idle dimming. */
export interface DisplayConfig {
  enabled?: boolean;
  /** "oled" (default) or "nextion". */
  type?: string;
  nextion?: NextionConfig;
  /** "ssd1306" (0.96 inch) or "sh1106" (1.3 inch). */
  controller?: string;
  bus?: number;
  /** "0x3c" or "0x3d". */
  address?: string;
  rotate180?: boolean;
  /** "low", "medium" or "high". */
  brightness?: string;
  invert?: boolean;
  /** Minutes without a call before the display dims or blanks; 0 or unset is never. */
  idleMinutes?: number;
  /** "dim" or "blank". */
  idleAction?: string;
}
/** GET /api/display. `found` is true while the display answers. */
export interface DisplayStatus {
  type?: string; enabled: boolean; found: boolean; error?: string; controller?: string; bus?: number; address?: string; testing: boolean;
  /** Nextion: the port, its speed and the layout. */
  port?: string; baud?: number; layout?: string;
  /** Nextion: whether the way to the screen is there. */
  nextion?: NextionCheck;
}
/** Whether the way to a Nextion screen is there: for a serial port that the device exists, for "modem" that the MMDVM hat is present. */
export interface NextionCheck { port: string; modem: boolean; exists: boolean; hatPresent: boolean; problem?: string }
/** The settings of a radio interface (a preset's defaults, or what runs). */
export interface RadioInterface {
  preset: string; audio: boolean; pttPin: number; pttActiveLow: boolean; cos: string; cosActiveLow: boolean;
  ctcss: string; ctcssActiveLow: boolean; sa818: boolean;
  /** The SA818 serial port choice (auto, usb, uart or a /dev path); absent when the preset has none. */
  sa818Port?: string;
  /** The GPIO (1 to 4) of the board's carrier light, absent when it has none. */
  cosLed?: number;
  /** A K4H818 module the node programs, its serial port choice and reset method (auto, dtr or gpio19). */
  k4h818?: boolean; k4h818Port?: string; k4h818Reset?: string;
}
/** The K4H818's audio filters, true meaning on; unset flags are on. */
export interface K4H818Filters { emphasis?: boolean; voiceHighPass?: boolean; voiceLowPass?: boolean; toneLowPass?: boolean; toneHighPass?: boolean; rssiLowPass?: boolean }
/** Station.radio.k4h818: what the node programs into a K4H818. Unset numbers take the vendor defaults (squelch 5, volume 30, TX gain 11). txMHz 0 or unset is rxMHz. */
export interface K4H818Config {
  port?: string; reset?: string;
  rxMHz?: number; txMHz?: number; rxTone?: string; txTone?: string; rxSte?: boolean; txSte?: boolean;
  squelch?: number; volume?: number; txGain?: number;
  filters?: K4H818Filters;
}
/** K4H818 settings in the module's units (kHz, raw gains), as the node records and reads them. */
export interface K4H818Settings {
  rxKHz: number; txKHz: number; rxTone?: string; txTone?: string; rxSte?: boolean; txSte?: boolean;
  squelch: number; volume1: number; volume2: number; txGain: number;
  filters: Required<K4H818Filters>;
}
/** The module's registers as AT+93 returns them (the vendor's field names). */
export type K4H818Registers = Record<string, number>;
/** One K4H818 session: the firmware version, the configuration read back (raw and decoded) and the fields that read back differently. */
export interface K4H818Result { firmware: string; readBack: K4H818Registers; settings: K4H818Settings; programmed: boolean; mismatch?: string[]; warnings?: string[]; at: string }
/** GET /api/radio/k4h818. */
export interface K4H818Info {
  available: boolean; device?: string; deviceError?: string; port?: string; reset?: string;
  programmed?: { at: string; settings: K4H818Settings }; last?: K4H818Result; /** Nobody has tried this board (the PiHat). */ untested: boolean;
}
export interface Sa818Filter { emphasis?: boolean; highPass?: boolean; lowPass?: boolean }
/** What the SA818's filters were last programmed to (from its state file); absent when never programmed. */
export interface Sa818Programmed { emphasis: boolean; highPass: boolean; lowPass: boolean; at?: string }
/** What the SA818 was last programmed with besides the frequency and tone; tail is absent when no tail command was sent. */
export interface Sa818Last { squelch: number; volume: number; tail?: boolean; filters: Sa818Programmed; at?: string }
/** group: the picker group, such as "SA818 radio board"; absent for presets listed on their own. */
export interface RadioPreset { name: string; title: string; description: string; group?: string; defaults: RadioInterface }
/** The Pi's serial port as the node saw it at startup (only without a USB serial bridge). */
export interface RadioUART { device: string; target?: string; exists: boolean; console?: string; probed: boolean; answered: boolean; reason?: string }
/** GET /api/radio/sa818/serial: whether the Pi's serial port is ready for an SA818. */
export interface Sa818SerialCheck {
  model: string; pi: boolean; device: string; target?: string; exists: boolean; group?: string; mode?: string; nodeAccess: boolean;
  uartEnabled: boolean; consoleConfigured: boolean; consoleRunning: boolean; console?: string;
  probed: boolean; answered: boolean; probeError?: string; ready: boolean; prepared: boolean; rebootNeeded: boolean; problems?: string[];
}
/** POST /api/radio/sa818/serial/prepare. */
export interface Sa818SerialPrepare { model: string; method: string; changes: string[]; notes?: string[]; rebootNeeded: boolean; reasons?: string[] }
/** GET /api/radio/info. */
export interface RadioInfo {
  present: boolean; detected: boolean; chip?: string; usbId?: string; product?: string; busPath?: string; shari: boolean;
  interface: RadioInterface; preset: string; presets: RadioPreset[]; resolved?: RadioInterface; restartRequired?: boolean;
  sa818Filters?: Sa818Programmed;
  sa818Programmed?: Sa818Last;
  /** What automatic resolves to on this node (shari-usb, shari-pihat or none); absent on an old node. serialBridge: a CH340 was found. */
  guess?: string; serialBridge?: boolean; uart?: RadioUART;
  /** The SA818's serial device in use, or why none was found. */
  sa818Device?: string; sa818DeviceError?: string;
  /** The K4H818's serial device in use, or why none was found. */
  k4h818Device?: string; k4h818DeviceError?: string;
  /** True on a 32-bit board (armhf), where analog radio interfaces are not supported (not blocked: the pages warn). */
  audioUnsupported?: boolean; audioUnsupportedReason?: string;
}
export interface Reading { RMSDb: number; PeakDb: number; Active: boolean; Clipped: number; Frames: number }
/** GET and PUT /api/radio: the sound chip's levels. -1 means the chip has no such control. */
export interface RadioLevels {
  CaptureVolume: number; PlaybackVolume: number;
  /** The sound chip's hardware steps (0 or absent: no such control): a control has Steps+1 positions, 0..Steps, and the volume is Step/Steps. Db is the gain at the step, null without dB information. */
  CaptureSteps?: number; CaptureStep?: number; CaptureDb?: number | null; PlaybackSteps?: number; PlaybackStep?: number; PlaybackDb?: number | null; BoostAvailable?: boolean; Boost?: boolean; Rx: Reading; Tx: Reading; DroppedRx: number; DroppedTx: number; Xruns: number;
}

/** One row of GET /api/heard: who was heard on which mode. */
export interface Heard {
  mode: string; callsign?: string; name?: string; place?: string; id?: number; target?: string;
  /** "rf" when the call came in over the radio (the MMDVM hat), "local" for a station on an analog radio, absent when it came from the network. */ via?: string; slot?: number;
  start: string; end?: string; durationNs?: number;
  /** A network call with no speech: never sent to the radio. */ noAudio?: boolean;
  /** Received quality of an RF call on the hat, as fractions (0.008 is 0.8 %). */ ber?: number; loss?: number;
}

/** One talkgroup of an IPSC3 server (GET /api/ipsc3). */
export interface IPSC3Talkgroup { tg: number; name?: string; slot?: number; /** The server's call channel: sent without a link. */ static?: boolean; /** Can be heard, not talked on. */ listenOnly?: boolean; /** Seconds a linked talkgroup stays with no voice on it (absent: unknown). */ campTimeout?: number }
/** An IPSC3 server (GET /api/ipsc3): `hosts` are the names and addresses it is reached at, `talkgroups` are empty until the list is downloaded. */
export interface IPSC3Server { id: string; name: string; hosts: string[]; talkgroups?: IPSC3Talkgroup[] }
/** A reflector or master of GET /api/hostlists. */
/** One entry of a host list. `aliases` are other hosts of the same master (the IPSC3 servers), so a saved address on one of them is this entry. */
export interface HostItem { value: string; name: string; detail?: string; address: string; port: number; password?: string; aliases?: string[] }
export interface HostList { mode: string; items: HostItem[]; truncated?: boolean; etag: string }
/** One downloaded list in GET /api/hostlists/status: dmr, ysf, p25, nxdn, m17, dplus, dextra or dcs. */
export interface HostListState { entries: number; updated?: string; checked?: string; error?: string }
/** The AllStar node list in GET /api/hostlists/status. */
export interface NodelistState { count: number; updated: string | null; source: string; error: string | null; busy?: boolean }
/** GET /api/hostlists/status (and the answer of the refresh): nextManual is when the next manual refresh is allowed. */
export interface HostListsStatus { busy?: boolean; lists: Record<string, HostListState>; nextManual?: string; nodelist?: NodelistState }

/** A favorite: a saved target of one mode (GET /api/favorites). */
export interface Favorite { id: number; mode: string; target: string; label: string; group: string; position: number; pinned: boolean;
  /** The place in the Pinned row, which orders the pinned favorites of all modes together (meaningful while pinned). */
  pinPosition: number; info: NodeInfo | null;
  /** The timeslot (1 or 2) of a favorite of a DMR mode that runs on both slots; absent means the default, slot 2. */
  slot?: number }

/** The state of the nodespot-node systemd unit. */
export interface NodeService { available: boolean; service?: { unit: string; description: string; active: string; sub: string; enabled: string; since: string } }

export interface SystemInfo {
  hostname: string; cpuTemp: number | null; load: number[]; memTotal: number; memAvailable: number;
  uptime: number; node: { running: boolean; mode: string; uptime: number | null; error: string | null }; version: string;
  updateAvailable?: boolean; updateVersion?: string;
}
export interface About {
  version: string; nodeRunning: boolean; nodeStarted: string;
  platform: { os: string; arch: string; model: string; distro: string; kernel: string; hardware: string };
}
/** modeOrder: the order the user put the modes in (the rest follow in the built-in order). GET /api/settings (and the SSE hello and settings events). hiddenModes: the modes hidden before 1.5.0 (only read while addedModes is null). addedModes: the modes in the Dashboard's mode row and the pickers; null on a node from before 1.5.0 that never saved it (every mode not hidden counts), [] on a new node. */
export interface Settings { hiddenModes?: string[]; modeOrder?: string[]; /** The user's order of each mode's static talkgroups (mode name to TG numbers; the rest follow by number). Kept on the node only. */ staticOrder?: Record<string, number[]>; addedModes?: string[] | null; /** Push-to-talk from the browser is on (Settings > Sound); off until read. */ webPtt?: boolean; /** The push-to-talk button is held (default: one press starts, the next stops). */ holdToTalk?: boolean; /** Space is always held (default true); false: as the button. */ spaceHolds?: boolean; /** The node came from a version with Listen on the tiles: the Dashboard says where it is now, until Got it. */ listenMoved?: boolean; [key: string]: unknown }

// ---- Backup and restore (docs/BACKUP.md, /api/backup/*, /api/restore/*). Admin only.
export interface BackupInfo { node: boolean; secrets: boolean; sa818: boolean }
/** `encrypt` with `password` (the account's own) encrypts the file (docs/BACKUP.md "Encrypted backups"). */
export interface BackupSelection { secrets: boolean; encrypt?: boolean; password?: string }
export interface RestoreWarning { code: string; message: string }
export interface RestoreRadio { bandwidth: string; rxMHz: number; txMHz: number; rxTone: string; txTone: string; squelch: number }
export interface RestorePreview {
  backup: { hostname: string; created: string; createdBy: string; nodespotVersion: string; arch: string; osId?: string; osCodename?: string; osName?: string; callsign: string; channel: string };
  node: { arch: string; osId?: string; osCodename?: string; osName?: string; callsign: string };
  warnings: RestoreWarning[];
  favorites: number; schedules: number;
  checklist: { item: string; value: string }[];
  radio: RestoreRadio | null;
  parts: { node: boolean; sa818: boolean; secrets: boolean; conf: boolean };
  /** The modes the restored node will have set up. */
  modes: string[];
  /** Modes restored without their password: none in the backup and none on this node. Their other settings are kept; the password is entered again after the restore. */
  missingSecrets: string[];
}
export interface RestoreUpload { id: string; preview: RestorePreview }
export interface RestoreStep { name: string; ok: boolean; detail: string }
export interface RestoreApplyResult { ok: boolean; steps: RestoreStep[]; restarting: boolean; error?: string }
export interface ConfigHealthCheck { name: string; ok: boolean; detail: string }
export interface RestoreResult {
  at: string; backupCreated: string; steps: RestoreStep[];
  health: { ok: boolean; pending?: boolean; checks: ConfigHealthCheck[] }; checklist: { item: string; value: string }[];
}

// ---- Schedules (docs/SCHEDULES.md): a window selects a mode with a target, and disconnects at its end.
export interface Schedule {
  id: number; name: string; enabled: boolean; mode: string; target: string;
  /** DMR slot (1 or 2) for a mode that holds a talkgroup per slot: a connect tunes only that slot, a disconnect drops only it. Absent or 0: the node picks. */
  slot?: number;
  action: 'connect' | 'disconnect';
  /** Weekly: days of week, 0 = Sunday .. 6 = Saturday. Empty for a one-off. */
  days: number[];
  /** One-off: YYYY-MM-DD, else "". */
  date: string;
  start: string; end: string;
  lastRun: string | null; lastResult: string;
}
/** Body of POST/PUT /api/schedules: a Schedule without the server-side fields. */
export type ScheduleInput = Omit<Schedule, 'id' | 'lastRun' | 'lastResult'>;
export interface ScheduleEvent { at: string; id: number; name: string; mode: string; target: string; action: 'connect' | 'disconnect' }
export type ManualAction = 'pause' | 'pause_today' | 'cancel';
/** Cancel mode: windows canceled by a manual action, while they would still be running. */
export interface CancelNotice { reason: string; at: string; until: string; ids: number[]; names: string[] }
export interface SchedulesSnapshot {
  enabled: boolean; pausedReason: string; pausedAt: string | null; resumeAt: string | null;
  manualAction: ManualAction; lastCancel: CancelNotice | null; timezone: string; now: string;
  schedules: Schedule[]; active: { id: number; start: string; end: string }[]; upcoming: ScheduleEvent[];
}

// System tab (docs/API.md "System").
export interface HostStatus { hostname: string; prettyHostname: string; os: string; hostnameAvailable: boolean; hostnamectlAvailable: boolean; hostnamectlMissing: boolean; timezone: string; ntp: boolean; ntpSynchronized: boolean; canNtp: boolean; localRtc: boolean; timeAvailable: boolean; now: string; clock: string }
export interface HostPatch { hostname?: string; timezone?: string; ntp?: boolean }
export interface SysLogs { unit: string; lines: number; since: string; text: string; truncated: boolean; available: boolean }
export interface SysService { unit: string; description: string; active: string; sub: string; enabled: string; since: string }
export interface SysServices { available: boolean; services: SysService[] }
export interface NetAddr { family: string; addr: string; prefix: number; scope: string; dynamic: boolean }
export interface NetIface { name: string; state: string; kind: string; mac: string; mtu: number; addrs: NetAddr[] }
export interface NetRoute { family: string; gateway: string; dev: string; metric: number }
export interface SysNetwork { available: boolean; interfaces: NetIface[]; gateways: NetRoute[]; dns: string[]; dnsSource: string }
export interface DiagItem { name: string; desc: string }
export interface DiagPlan { items: DiagItem[]; excluded: string[]; redacted: string[]; maxBytes: number; timeLimit: number; available: boolean; maskDefault: boolean }
export interface AuditEntry { id: number; time: string; user: string; action: string; detail: string }
export interface AuditPage { entries: AuditEntry[]; next: number | null }

// WiFi manager of the System tab (docs/API.md "WiFi").
export interface WifiDevice { name: string; type: string; state: string; connection: string; addrs: string[] }
export interface WifiHotspot { enabled: boolean; delaySeconds: number; active: boolean; ssid: string; address: string; firewall: string }
export interface WifiNetwork { id: string; name: string; ssid: string; priority: number; autoconnect: boolean; active: boolean; hidden: boolean; secured: boolean }
export interface WifiAP { ssid: string; signal: number; channel: number; security: string; secured: boolean; supported: boolean; inUse: boolean; saved: boolean }
export interface WifiState {
  available: boolean; reason?: string; hasWifi: boolean; radio: string; devices: WifiDevice[]; active: string; ethernet: boolean;
  hotspot: WifiHotspot; networks: WifiNetwork[]; viaWifi: boolean; viaHotspot: boolean;
}
export interface WifiScan { networks: WifiAP[]; note?: string }

// System > Terminal (docs/API.md "Browser terminal"); off by default.
export interface TerminalStatus { enabled: boolean; available: boolean; sessions: number; maxSessions: number; idleMinutes: number; maxHours: number }
export interface TerminalTicket { ticket: string; expiresIn: number }
// One live terminal session (attached or detached); GET /system/terminal/sessions.
export interface TerminalSessionInfo { id: string; owner: string; mine: boolean; started: number; attached: boolean; detachedSince?: number; linuxUser?: string }

/** One call of the Now Calling strip (GET /api/nowcalling, SSE "nowcalling"). `kind` is the mode name. */
export interface NowCall {
  id: string; kind: string; call?: string; first?: string; name?: string;
  city?: string; state?: string; country?: string; /** ISO 3166-1 alpha-2 code of the country, for the flag. */ cc?: string; location?: string; dmrId?: string;
  /** AllStar: the node and its node list entry. */
  node?: string; desc?: string;
  /** The talkgroup, room or reflector, and its name when known. */
  target?: string; targetName?: string;
  /** Where the name and place came from when not the radioid.net list ("hamdb.org"). */ source?: string;
  /** "rf" when the call came in over the radio (the MMDVM hat); slot is the DMR time slot. */ via?: string; slot?: number;
  /** An RF call heard while no mode is selected (kind "rf"): shown, not passed on. */ noMode?: boolean;
  /** A network call with no speech: never sent to the radio. */ noAudio?: boolean;
  start: string; end?: string; /** How long a finished call lasted (start and end are whole seconds). */ durationMs?: number; active: boolean;
}
export interface NowCalling { current: NowCall | null; recent: NowCall[];
  /** Present only while two calls run at once (one per DMR slot), ordered by slot; `current` is the one that started last. */
  calls?: NowCall[] }
/** The hamdb.org callsign lookup: on by default (off only when turned off). `cached` answers are kept, `today` requests were made in the last 24 hours (at most `dailyMax`); `pausedUntil` while a back-off holds requests back. */
export interface HamDBStatus { enabled: boolean; cached: number; today: number; dailyMax: number; pausedUntil?: string }
/** The radioid.net user list. */
export interface UserListStatus { enabled: boolean; entries: number; nxdnEntries?: number; updated?: string; checked?: string; error?: string; busy?: boolean; size?: number }

/** SSE "nodeevent": something a mode reported (a talker started or ended, a state change, an error, text). */
export interface NodeEvent {
  kind: 'talk_start' | 'talk_end' | 'state' | 'error' | 'text' | 'tgif' | 'config' | 'rfquality' | 'vocoder'; mode: string; at: string;
  talker?: Talker; state?: ModeState; target?: Target; text?: string; error?: string;
}

/** One BrandMeister talkgroup subscription of the hotspot; slot 0 is a simplex device. */
export interface BMSubscription { slot: number; talkgroup: number; kind: 'static' | 'dynamic' | 'timed' | 'autostatic'; expiresAt?: string;
  /** A static on a slot BrandMeister does not deliver for the current login type (slot 1/2 while simplex, slot 0 while duplex). */ wrongSlot?: boolean }
export interface BMInfo { id: number; callsign?: string; status?: string; master?: string; hardware?: string; firmware?: string }
/** GET /api/bm: the BrandMeister card. The API key itself is never sent, only keySet. */
export interface BMState {
  deviceId?: number; duplex: boolean; simplexSlot: number; info?: BMInfo; subscriptions: BMSubscription[];
  keySet: boolean; fetchedAt?: string; error?: string;
  /** What the node last moved between the duplex and simplex slots when the login type changed. */ staticsNote?: string;
}

/** GET /api/tgif: the TGIF static talkgroups card. The token itself is never sent, only tokenSet. known: the list was read from TGIF since the last login. */
export interface TGIFState {
  deviceId?: number; duplex: boolean; tokenSet: boolean; loggedIn: boolean; known: boolean; enabled: boolean; limit?: number;
  supportsTs1: boolean; supportsTs2: boolean; statics: { slot: number; talkgroup: number }[]; fetchedAt?: string; error?: string;
}

/** The DMR dial plan as saved (defaults omitted); GET/PUT /api/dialplan. Keys of codes are mode names. */
export interface DialPlan {
  modeSwitch?: boolean; /** Say the new mode's name on the air after a switch; omitted is on. */ announce?: boolean; switchIds?: number[]; unlinkTg?: number;
  /** The talk-through talkgroup: a group call to it talks on whatever is linked. Omitted is 7, 0 is off. */ talkTg?: number;
  codes?: Record<string, number>;
}
/** One row of the dial plan with the effective numbers. digits is the most digits the mode dials, 0 for a mode that is not dialed. */
export interface DialPlanRow { mode: string; title: string; code: number; defaultCode: number; digits: number }
export interface DialPlanInfo {
  plan: DialPlan; modeSwitch: boolean; /** The effective "Announce mode changes" setting. */ announce: boolean; unlinkTg: number;
  /** The effective talk-through talkgroup (0: off). */ talkTg: number;
  /** The station's own DMR ID, always allowed to switch (0: not set). */
  stationId: number;
  /** True when an MMDVM hat runs DMR: the allowed IDs, unlink talkgroup have an effect only then. */
  dmr: boolean;
  /** True for a sound-chip (analog) radio: the codes are keyed as DTMF, and only the switch, the codes and the announcement apply. */
  analog?: boolean;
  /** True when an MMDVM hat runs YSF: the radio connects to the codes and numbers as Wires-X rooms. */
  ysf?: boolean;
  modes: DialPlanRow[];
}

/** One QSO of the log (GET /api/qso). Times are UTC ISO strings; no timeOff: the QSO is in progress. */
export interface Qso {
  id: number; call: string; timeOn: string; timeOff?: string; mode: string; tg?: string; link?: string; dmrId?: string; freqMHz?: number; band?: string;
  rstSent?: string; rstRcvd?: string; name?: string; grid?: string; notes?: string; stationCallsign?: string; myGrid?: string; createdAt: string; updatedAt: string; exportedAt?: string;
}
/** The body of POST and PUT /api/qso: a QSO without the bookkeeping, and force to save a duplicate on purpose. */
export type QsoInput = Omit<Qso, 'id' | 'createdAt' | 'updatedAt' | 'exportedAt'> & { force?: boolean };
/** The answer of POST /api/qso/import: how many QSOs were added, how many were already in the log, and the records that were skipped (the first ones, with the reason). */
export interface QsoImportResult { imported: number; duplicates: number; skipped: number; errors: { record: number; reason: string }[] }
export interface QsoPage { items: Qso[]; total: number; limit: number; offset: number }
/** GET /api/qso/defaults. clockSynced is null when the node cannot tell. */
export interface QsoDefaults { stationCallsign: string; gridSquare: string; frequencyMHz: number; band: string; clockSynced: boolean | null;
  /** The band and frequency of the last QSO that has a band ("" and 0 for none): the prefill when the node does not know its frequency. */
  lastBand?: string; lastFreqMHz?: number;
  /** The station's own calls and DMR/NXDN IDs (the station's and the modes'), so a Log QSO click on the own transmission starts with no call. */
  ownCalls?: string[]; ownIds?: string[] }
/** The answer of the call lookup of the log dialogs: "" for what is not known. `source` is "radioid.net" or "hamdb.org" for the name. */
export interface QsoLookup { name: string; grid: string; source?: string }
/** The filter of the list and the export (UTC; from and to are YYYY-MM-DD or YYYY-MM-DDTHH:MM). */
export interface QsoQuery { q?: string; /** Exactly this call (case-insensitive). */ call?: string; mode?: string; from?: string; to?: string; open?: boolean; ended?: boolean; since?: boolean; /** Only QSOs with no band. */ noband?: boolean; /** Export: leave out the QSOs with no band. */ skipNoBand?: boolean; limit?: number; offset?: number }

/** What a ready-made image does on its first start (GET /api/setup); absent when there is none or it is over. */
export interface FirstRun {
  state: 'running' | 'offline' | 'failed' | 'restarting';
  step: 'starting' | 'network' | 'nodespot' | 'system';
  phase?: 'download' | 'install';
  /** 0-100 for the current phase of the current step. */
  percent?: number;
  /** The number of system packages being updated. */
  packages?: number;
  error?: string;
}
/** GET /api/setup. */
export interface SetupStatus {
  /** Nobody has ever signed in to this node. */
  needed: boolean;
  hotspot?: boolean;
  station?: boolean;
  /** Sign-in is with a Linux user (true) or with nodespot's own account (false). */
  linuxLogin: boolean;
  /** Linux users sign in, but this computer has none who could. */
  nobody?: boolean;
  firstRun?: FirstRun;
}
