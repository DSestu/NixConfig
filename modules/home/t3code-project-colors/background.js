// Alt+Shift+R: reload the extension from disk. The tabs are reloaded from
// onInstalled, which fires after the reload, so they get the new content script.
chrome.commands.onCommand.addListener((command) => {
  if (command === "reload-extension") chrome.runtime.reload();
});

chrome.runtime.onInstalled.addListener(async () => {
  const tabs = await chrome.tabs.query({ url: "https://app.t3.codes/*" });
  for (const tab of tabs) chrome.tabs.reload(tab.id);
});
