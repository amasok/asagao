// The service worker. Chrome stops it when it has nothing to do: nothing is kept in a
// variable, and every listener is set here, as the file is read.

// The icon opens the panel.
chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true });

chrome.runtime.onInstalled.addListener((details) => {
  if (details.reason === "install") {
    chrome.tabs.create({ url: chrome.runtime.getURL("setup.html") });
  }
});
