// Small stand-ins for Chrome and for a page, for the tests of the extension.

export function event() {
  const listeners = [];
  return {
    addListener: (f) => listeners.push(f),
    fire: (...args) => listeners.map((f) => f(...args)),
  };
}

// fakeChrome keeps the ports that were opened and the messages posted to each.
export function fakeChrome({ ui = "ja", messages = {}, native } = {}) {
  const ports = [];
  const chrome = {
    ports,
    reloads: 0,
    i18n: {
      getUILanguage: () => ui,
      getMessage: (name, args = []) => [messages[name] ?? name, ...args].join(" ").trim(),
    },
    runtime: {
      connectNative(host) {
        const port = {
          host,
          sent: [],
          disconnected: false,
          onMessage: event(),
          onDisconnect: event(),
          postMessage(m) {
            if (port.disconnected) throw new Error("Attempting to use a disconnected port object");
            port.sent.push(m);
          },
          disconnect() {
            port.disconnected = true;
          },
          // what Chrome does when the program ends
          die() {
            port.disconnected = true;
            port.onDisconnect.fire(port);
          },
        };
        ports.push(port);
        return port;
      },
      sendNativeMessage: native,
      reload: () => chrome.reloads++,
    },
  };
  return chrome;
}

// fakeDocument has the elements a page looks for, by id.
export function fakeDocument(ids) {
  const els = new Map(
    ids.map((id) => {
      const on = {};
      return [
        id,
        {
          dataset: { msg: id },
          hidden: false,
          textContent: "",
          addEventListener: (name, f) => (on[name] = f),
          click: () => on.click(),
        },
      ];
    }),
  );
  return {
    documentElement: {},
    getElementById: (id) => els.get(id),
    querySelectorAll: () => [...els.values()],
  };
}

// settled lets what was resolved run on.
export const settled = () => new Promise((resolve) => setImmediate(resolve));
