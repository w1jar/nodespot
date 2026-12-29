// The Listen player inside an AudioWorklet (secure context only; plain http
// uses a ScriptProcessorNode on the main thread, see listen.svelte.ts). The
// same Player (jitter buffer + resampler) runs here, on the audio thread; the
// main thread posts the 8 kHz PCM chunks and gets back what it needs for the
// meter and the debug stats line. Built as a separate asset (?worker&url), so
// the import of ./listen is bundled in.
import { Booster, Player } from './listen';

// The worklet scope's globals are not in the DOM typings.
declare const sampleRate: number;
declare class AudioWorkletProcessor {
  readonly port: MessagePort;
  constructor(options?: unknown);
}
declare function registerProcessor(name: string, ctor: new (options: { processorOptions?: { rate?: number; boost?: number } }) => AudioWorkletProcessor): void;

const REPORT_EVERY_MS = 50;

class ListenPlayer extends AudioWorkletProcessor {
  private player: Player;
  private booster: Booster;
  private sinceReport = 0;
  private wantCounts = false;

  constructor(options: { processorOptions?: { rate?: number; boost?: number } }) {
    super(options);
    this.player = new Player(options.processorOptions?.rate ?? sampleRate);
    this.booster = new Booster(sampleRate, options.processorOptions?.boost ?? 1);
    this.port.onmessage = (e: MessageEvent) => {
      const d = e.data;
      if (d instanceof Float32Array) this.player.push(d);
      else if (d && d.type === 'stats') this.wantCounts = true;
      else if (d && d.type === 'flush') this.player.flush();
      else if (d && d.type === 'boost') this.booster.boost = d.boost;
    };
  }

  process(_inputs: Float32Array[][], outputs: Float32Array[][]): boolean {
    const out = outputs[0]?.[0];
    if (!out) return true;
    this.player.pull(out);
    this.booster.process(out);
    this.sinceReport += out.length / sampleRate * 1000;
    if (this.sinceReport >= REPORT_EVERY_MS) {
      this.sinceReport = 0;
      const msg: { played: number[]; buffered: number; counts?: ReturnType<Player['takeCounts']> } = { played: this.player.played.slice(), buffered: this.player.buffered };
      if (this.wantCounts) { msg.counts = this.player.takeCounts(); this.wantCounts = false; }
      this.port.postMessage(msg);
    }
    return true;
  }
}

registerProcessor('listen-player', ListenPlayer);
