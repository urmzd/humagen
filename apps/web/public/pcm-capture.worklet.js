/**
 * Live voice's microphone tap, run on the audio thread: the input as 16-bit
 * little-endian PCM at 24 kHz, the rate the server takes, posted every 100 ms
 * with its peak level. The context may run at another rate, so each sample
 * is picked at 24 kHz from the one nearest it.
 */
const RATE = 24000;
const FRAME = 2400;

class PcmCapture extends AudioWorkletProcessor {
  constructor() {
    super();
    this.step = sampleRate / RATE;
    this.at = 0;
    this.out = new Int16Array(FRAME);
    this.n = 0;
    this.peak = 0;
  }

  process(inputs) {
    const input = inputs[0]?.[0];
    if (!input) return true;
    for (; this.at < input.length; this.at += this.step) {
      const v = Math.max(-1, Math.min(1, input[Math.floor(this.at)] ?? 0));
      this.peak = Math.max(this.peak, Math.abs(v));
      this.out[this.n++] = v < 0 ? v * 0x8000 : v * 0x7fff;
      if (this.n === FRAME) {
        this.port.postMessage({ pcm: this.out.buffer, level: this.peak }, [this.out.buffer]);
        this.out = new Int16Array(FRAME);
        this.n = 0;
        this.peak = 0;
      }
    }
    this.at -= input.length;
    return true;
  }
}

registerProcessor("pcm-capture", PcmCapture);
