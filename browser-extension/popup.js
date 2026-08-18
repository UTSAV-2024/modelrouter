const input = document.getElementById('url');
const status = document.getElementById('status');

chrome.storage.sync.get('routerUrl').then(({ routerUrl }) => {
  input.value = routerUrl || 'http://localhost:8080';
});

document.getElementById('save').addEventListener('click', async () => {
  await chrome.storage.sync.set({ routerUrl: input.value.trim() || 'http://localhost:8080' });
  status.textContent = 'saved';
  setTimeout(() => (status.textContent = ''), 1500);
});
