export const PROTOCOL = "intra.relay.v1";
export const TOKEN_PREFIX = "intra.token.";

export const FRAME_BYTES = 256 * 1024;
export const CLIENTS = 32;
export const QUEUE_FRAMES = 256;
export const QUEUE_BYTES = 1024 * 1024;
/** More than this waiting to leave a socket and its reader is too slow. Holds a whole queue. */
export const UNSENT_BYTES = 2 * 1024 * 1024;

export const CLOSE = {
  tooBig: 1009,
  token: 4001,
  replaced: 4002,
  newLease: 4003,
  staleLease: 4004,
  full: 4005,
  slow: 4006,
  rate: 4007,
  protocol: 4008,
  silent: 4009,
  spent: 4010,
} as const;

/** A message counts for the day as at least so much: a tiny one costs us as much as this. */
export const LEAST_BYTES = 4096;
/** What passed today is written down after this much more, so an object that is evicted forgets no more than that. */
export const COUNTED_BYTES = 1024 * 1024;

const BURST_SECONDS = 5;

/**
 * A token bucket for messages and bytes together. It lives in memory only: the object is evicted
 * after about ten idle seconds, by when a five-second bucket is full again anyway.
 */
export class Bucket {
  private messages: number;
  private bytes: number;
  private at = Date.now();

  constructor(
    private readonly messagesPerSecond: number,
    private readonly bytesPerSecond: number,
  ) {
    this.messages = messagesPerSecond * BURST_SECONDS;
    this.bytes = bytesPerSecond * BURST_SECONDS;
  }

  /** False when this message is over the rate. */
  take(size: number): boolean {
    const now = Date.now();
    const seconds = (now - this.at) / 1000;
    this.at = now;
    this.messages =
      Math.min(
        this.messagesPerSecond * BURST_SECONDS,
        this.messages + seconds * this.messagesPerSecond,
      ) - 1;
    this.bytes =
      Math.min(this.bytesPerSecond * BURST_SECONDS, this.bytes + seconds * this.bytesPerSecond) -
      size;
    return this.messages >= 0 && this.bytes >= 0;
  }
}
