function paint() {
  const canvas = new OffscreenCanvas(32, 32);
  const g = canvas.getContext("2d");
  g.fillStyle = "#e0a020";
  g.fillRect(0, 0, 32, 32);
  chrome.action.setIcon({ imageData: { 32: g.getImageData(0, 0, 32, 32) } });
  chrome.action.setBadgeText({ text: "7" });
}
chrome.runtime.onInstalled.addListener(paint);
chrome.runtime.onStartup.addListener(paint);
paint();
