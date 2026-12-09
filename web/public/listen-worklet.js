// AudioWorklet of Listen: plays the audio the page posts (Float32Array chunks
// at the context's rate) through a jitter buffer. It starts once `target`
// samples are queued, plays silence on underrun and starts over, and drops the
// oldest audio when more than target + slack is queued.
class ListenPlayer extends AudioWorkletProcessor {
  constructor(options) {
    super();
    const o = options.processorOptions || {};
    this.target = o.target || 1200;
    this.max = this.target + (o.slack || 0.2 * sampleRate);
    this.q = [];
    this.queued = 0;
    this.pos = 0;
    this.playing = false;
    this.port.onmessage = (e) => {
      this.q.push(e.data);
      this.queued += e.data.length;
      while (this.queued > this.max && this.q.length > 1) {
        this.queued -= this.q.shift().length - this.pos;
        this.pos = 0;
      }
    };
  }
  process(_in, outs) {
    const out = outs[0][0];
    if (!this.playing && this.queued >= this.target) this.playing = true;
    let i = 0;
    while (this.playing && i < out.length) {
      const c = this.q[0];
      if (!c) { this.playing = false; break; }
      out[i++] = c[this.pos++];
      this.queued--;
      if (this.pos >= c.length) { this.q.shift(); this.pos = 0; }
    }
    while (i < out.length) out[i++] = 0;
    return true;
  }
}
registerProcessor('listen-player', ListenPlayer);
