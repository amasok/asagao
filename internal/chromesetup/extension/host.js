// The messages between the extension and asagao ("asagao chrome host", Native Messaging).
// Nothing here knows what they are about.

export const HOST = "io.github.amasok.asagao";

// The version of the messages (internal/chromehost, protocolVersion).
export const PROTOCOL = 2;

// How long an answer is waited for: longer than the host lets a command take.
export const TIMEOUT = 12_000;

// HostError is a command that failed. code is the host's own, or one of these:
//   unreachable  asagao could not be started, or it ended
//   timeout      no answer came in time
//   bad_answer   what came is not an answer
export class HostError extends Error {
  constructor(code, supported) {
    super(code);
    this.name = "HostError";
    this.code = code;
    // With "protocol", the version the host knows.
    this.supported = supported;
  }
}

// read is what the answer says: its data, or the HostError to throw.
function read(answer) {
  if (answer === null || typeof answer !== "object") throw new HostError("bad_answer");
  if (answer.ok === true && answer.v === PROTOCOL) return answer.data;
  const code = answer.error?.code;
  if (answer.ok !== false || typeof code !== "string") throw new HostError("bad_answer");
  const { supported } = answer.error;
  throw new HostError(code, Number.isSafeInteger(supported) ? supported : undefined);
}

function message(id, lang, cmd, args) {
  const m = { v: PROTOCOL, id, lang, cmd };
  if (args !== undefined) m.args = args;
  return m;
}

// connect starts asagao and keeps it running until close, or until it ends: onClose is then
// called once. Only a page may use it: a port keeps a service worker awake.
export function connect(chrome, { lang, onClose = () => {}, timeout = TIMEOUT }) {
  const waiting = new Map(); // id → { resolve, reject, timer }
  let next = 1;
  let open = true;
  const port = chrome.runtime.connectNative(HOST);

  function settle(id, how) {
    const w = waiting.get(id);
    if (!w) return; // it was given up, or nothing asked for it
    waiting.delete(id);
    clearTimeout(w.timer);
    try {
      w.resolve(how());
    } catch (e) {
      w.reject(e);
    }
  }
  function end() {
    open = false;
    for (const id of [...waiting.keys()]) {
      settle(id, () => {
        throw new HostError("unreachable");
      });
    }
  }

  port.onMessage.addListener((answer) => {
    const id = answer?.id;
    if (Number.isSafeInteger(id) && id > 0) {
      settle(id, () => read(answer));
      return;
    }
    // The host could not tell which message it answers: none of them will be.
    for (const each of [...waiting.keys()]) settle(each, () => read(answer));
  });
  port.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // (read, or Chrome reports it as an error of the page)
    end();
    onClose();
  });

  return {
    send(cmd, args) {
      if (!open) return Promise.reject(new HostError("unreachable"));
      const id = next++;
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => {
          settle(id, () => {
            throw new HostError("timeout");
          });
        }, timeout);
        waiting.set(id, { resolve, reject, timer });
        try {
          port.postMessage(message(id, lang, cmd, args));
        } catch {
          settle(id, () => {
            throw new HostError("unreachable");
          });
        }
      });
    },
    // close ends asagao. onClose is not called.
    close() {
      if (!open) return;
      end();
      port.disconnect();
    },
  };
}

// once starts asagao for one command.
export async function once(chrome, { lang, timeout = TIMEOUT }, cmd, args) {
  let timer;
  const late = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new HostError("timeout")), timeout);
  });
  const asked = chrome.runtime.sendNativeMessage(HOST, message(1, lang, cmd, args)).catch(() => {
    throw new HostError("unreachable");
  });
  try {
    return read(await Promise.race([asked, late]));
  } finally {
    clearTimeout(timer);
  }
}
