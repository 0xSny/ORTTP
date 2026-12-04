import './styles.css';
import { invoke } from '@tauri-apps/api/core';

interface ClipItem {
  id: string;
  kind: 'text' | 'image';
  text?: string;
  imageUrl?: string;
  thumbUrl?: string;
  mimeType?: string;
  fileName?: string;
  size?: number;
  width?: number;
  height?: number;
  sender: string;
  createdAt: string;
  expiresAt?: string;
}

const DEFAULT_SERVER = 'http://192.168.1.75:8765';

const connDot = document.getElementById('connDot')!;
const connText = document.getElementById('connText')!;
const autoCopyBtn = document.getElementById('autoCopyBtn')!;
const pinBtn = document.getElementById('pinBtn')!;
const settingsBtn = document.getElementById('settingsBtn')!;
const settingsPanel = document.getElementById('settingsPanel')!;
const serverUrlInput = document.getElementById('serverUrlInput') as HTMLInputElement;
const deviceNameInput = document.getElementById('deviceNameInput') as HTMLInputElement;
const tokenInput = document.getElementById('tokenInput') as HTMLInputElement;
const testConnBtn = document.getElementById('testConnBtn')!;
const clearAllBtn = document.getElementById('clearAllBtn')!;
const saveSettingsBtn = document.getElementById('saveSettingsBtn')!;
const pasteSendBtn = document.getElementById('pasteSendBtn')!;
const fileInput = document.getElementById('fileInput') as HTMLInputElement;
const textInput = document.getElementById('textInput') as HTMLTextAreaElement;
const sendTextBtn = document.getElementById('sendTextBtn')!;
const dropZone = document.getElementById('dropZone')!;
const listEl = document.getElementById('list')!;
const toastEl = document.getElementById('toast')!;
const lightbox = document.getElementById('lightbox')!;
const lightboxImg = document.getElementById('lightboxImg') as HTMLImageElement;
const lbCopyBtn = document.getElementById('lbCopyBtn')!;
const lbSaveBtn = document.getElementById('lbSaveBtn')!;
const lbCloseBtn = document.getElementById('lbCloseBtn')!;

let serverUrl = normalizeUrl(localStorage.getItem('orttp_server_url') || DEFAULT_SERVER);
let deviceName = localStorage.getItem('orttp_device_name') || 'Windows';
let token = localStorage.getItem('orttp_token') || '';
let autoCopy = localStorage.getItem('orttp_auto_copy') === '1';
let alwaysOnTop = false;
let items: ClipItem[] = [];
let ws: WebSocket | null = null;
let reconnectTimer: number | null = null;
let reconnectAttempt = 0;
let currentLightboxItem: ClipItem | null = null;
const recentSentIds = new Set<string>();

function normalizeUrl(raw: string): string {
  let u = raw.trim();
  if (!u) u = DEFAULT_SERVER;
  if (!/^https?:\/\//i.test(u)) u = 'http://' + u;
  return u.replace(/\/+$/, '');
}

function showToast(msg: string) {
  toastEl.textContent = msg;
  toastEl.classList.add('show');
  window.clearTimeout((showToast as unknown as { _t?: number })._t);
  (showToast as unknown as { _t?: number })._t = window.setTimeout(() => {
    toastEl.classList.remove('show');
  }, 1900);
}

function authHeaders(extra: Record<string, string> = {}): Record<string, string> {
  return token ? { ...extra, 'X-Token': token } : extra;
}

function fullUrl(path: string): string {
  const base = path.startsWith('http') ? path : `${serverUrl}${path}`;
  if (!token) return base;
  const sep = base.includes('?') ? '&' : '?';
  return `${base}${sep}token=${encodeURIComponent(token)}`;
}

function setConnected(ok: boolean, label: string) {
  connDot.classList.toggle('on', ok);
  connText.textContent = label;
}

function syncToolbarState() {
  autoCopyBtn.classList.toggle('active', autoCopy);
  pinBtn.classList.toggle('active', alwaysOnTop);
  serverUrlInput.value = serverUrl;
  deviceNameInput.value = deviceName;
  tokenInput.value = token;
}

async function fetchItems() {
  try {
    const res = await fetch(`${serverUrl}/api/items?limit=100`, {
      headers: authHeaders(),
    });
    if (res.status === 401) {
      setConnected(false, '口令错误');
      settingsPanel.classList.remove('hidden');
      return;
    }
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = (await res.json()) as { items?: ClipItem[] };
    items = data.items || [];
    render();
  } catch {
    setConnected(false, '未连接');
  }
}

function connectWS() {
  if (reconnectTimer !== null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (ws) {
    ws.onclose = null;
    ws.close();
    ws = null;
  }

  const wsBase = serverUrl.replace(/^http/i, 'ws');
  const wsUrl = token
    ? `${wsBase}/ws?token=${encodeURIComponent(token)}`
    : `${wsBase}/ws`;

  setConnected(false, '连接中...');
  const socket = new WebSocket(wsUrl);
  ws = socket;

  socket.onopen = () => {
    reconnectAttempt = 0;
    setConnected(true, '已连接 N1');
    void fetchItems();
  };

  socket.onmessage = (ev) => {
    try {
      const msg = JSON.parse(ev.data) as {
        type: string;
        item?: ClipItem;
        id?: string;
      };
      if (msg.type === 'item_created' && msg.item) {
        const created = msg.item;
        items = [created, ...items.filter((x) => x.id !== created.id)].slice(0, 100);
        render();
        if (autoCopy && !recentSentIds.has(created.id) && created.sender !== deviceName) {
          void copyItem(created, true);
        }
      } else if (msg.type === 'item_deleted' && msg.id) {
        items = items.filter((x) => x.id !== msg.id);
        render();
      } else if (msg.type === 'items_cleared') {
        items = [];
        render();
      }
    } catch {
      // ignore malformed frame
    }
  };

  socket.onclose = () => {
    setConnected(false, '重连中...');
    const delay = Math.min(10000, 1000 * Math.pow(1.6, reconnectAttempt));
    reconnectAttempt += 1;
    reconnectTimer = window.setTimeout(connectWS, delay);
  };
}

function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function formatTTL(expiresAt?: string): string {
  if (!expiresAt) return '';
  const diffMs = new Date(expiresAt).getTime() - Date.now();
  if (Number.isNaN(diffMs)) return '';
  if (diffMs <= 0) return '即将销毁';
  const mins = Math.ceil(diffMs / 60000);
  return `${mins}分钟后销毁`;
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function render() {
  if (!items.length) {
    listEl.innerHTML = `<div class="empty">暂无记录<br/>按 <b>Ctrl+V</b> 贴图/贴字，或点击上方 <b>粘贴并发送</b></div>`;
    return;
  }

  listEl.innerHTML = '';
  for (const item of items) {
    const card = document.createElement('div');
    card.className = 'card';

    const meta = document.createElement('div');
    meta.className = 'card-meta';
    const badge = document.createElement('span');
    badge.className = 'badge';
    badge.textContent = item.sender || 'Unknown';
    const timeEl = document.createElement('span');
    timeEl.textContent = formatTime(item.createdAt);
    meta.append(badge, timeEl);
    const ttlLabel = formatTTL(item.expiresAt);
    if (ttlLabel) {
      const ttlSpacer = document.createElement('span');
      ttlSpacer.className = 'spacer';
      const ttlEl = document.createElement('span');
      ttlEl.textContent = ttlLabel;
      meta.append(ttlSpacer, ttlEl);
    }
    card.appendChild(meta);

    if (item.kind === 'image' && item.imageUrl) {
      const img = document.createElement('img');
      img.className = 'card-thumb';
      img.src = fullUrl(item.thumbUrl || item.imageUrl);
      img.loading = 'lazy';
      img.onclick = () => openLightbox(item);
      card.appendChild(img);

      const info = document.createElement('div');
      info.className = 'card-img-info';
      const dims = item.width && item.height ? `${item.width}×${item.height} · ` : '';
      info.textContent = `${dims}${formatBytes(item.size)}`;
      card.appendChild(info);
    } else {
      const body = document.createElement('div');
      body.className = 'card-text';
      body.textContent = item.text || '';
      card.appendChild(body);
    }

    const actions = document.createElement('div');
    actions.className = 'card-actions';

    const copyBtn = document.createElement('button');
    copyBtn.className = 'btn-secondary';
    copyBtn.textContent = item.kind === 'image' ? '复制图片' : '复制文字';
    copyBtn.onclick = async () => {
      const ok = await copyItem(item, false);
      if (ok) {
        copyBtn.textContent = '✓ 已复制';
        copyBtn.classList.add('btn-copy-ok');
        window.setTimeout(() => {
          copyBtn.textContent = item.kind === 'image' ? '复制图片' : '复制文字';
          copyBtn.classList.remove('btn-copy-ok');
        }, 1400);
      }
    };
    actions.appendChild(copyBtn);

    if (item.kind === 'image' && item.imageUrl) {
      const saveBtn = document.createElement('button');
      saveBtn.className = 'btn-secondary';
      saveBtn.textContent = '保存';
      saveBtn.onclick = () => saveImageItem(item);
      actions.appendChild(saveBtn);
    }

    const spacer = document.createElement('span');
    spacer.className = 'spacer';
    actions.appendChild(spacer);

    const delBtn = document.createElement('button');
    delBtn.className = 'btn-danger';
    delBtn.textContent = '删除';
    delBtn.onclick = () => deleteItem(item.id);
    actions.appendChild(delBtn);

    card.appendChild(actions);
    listEl.appendChild(card);
  }
}

async function copyItem(item: ClipItem, fromAuto: boolean): Promise<boolean> {
  try {
    if (item.kind === 'text') {
      await invoke('clipboard_write_text', { text: item.text || '' });
      showToast(fromAuto ? `已自动复制来自 ${item.sender} 的文字` : '文字已复制到剪贴板');
      return true;
    }
    if (item.imageUrl) {
      await invoke('clipboard_write_image_url', {
        url: `${serverUrl}${item.imageUrl}`,
        token: token || null,
      });
      showToast(fromAuto ? `已自动复制来自 ${item.sender} 的图片` : '图片已复制到剪贴板');
      return true;
    }
    return false;
  } catch (err) {
    showToast(`复制失败: ${String(err)}`);
    return false;
  }
}

async function saveImageItem(item: ClipItem) {
  if (!item.imageUrl) return;
  try {
    const savedPath = await invoke<string>('save_image_url', {
      url: `${serverUrl}${item.imageUrl}`,
      token: token || null,
      fileName: item.fileName || `${item.id}.png`,
    });
    showToast(`已保存: ${savedPath}`);
  } catch (err) {
    showToast(`保存失败: ${String(err)}`);
  }
}

async function sendText(raw: string) {
  const text = raw.trim();
  if (!text) return;
  try {
    const res = await fetch(`${serverUrl}/api/text`, {
      method: 'POST',
      headers: authHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ text: raw, sender: deviceName }),
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const created = (await res.json()) as ClipItem;
    recentSentIds.add(created.id);
    textInput.value = '';
    showToast('文字已发送');
  } catch (err) {
    showToast(`发送失败: ${String(err)}`);
  }
}

async function sendImageFile(file: File) {
  const fd = new FormData();
  fd.append('file', file, file.name || 'image.png');
  fd.append('sender', deviceName);
  try {
    const res = await fetch(`${serverUrl}/api/image`, {
      method: 'POST',
      headers: authHeaders(),
      body: fd,
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const created = (await res.json()) as ClipItem;
    recentSentIds.add(created.id);
    showToast('图片已发送');
  } catch (err) {
    showToast(`图片发送失败: ${String(err)}`);
  }
}

async function sendClipboardNow() {
  try {
    const created = await invoke<ClipItem>('send_clipboard_now', {
      serverUrl,
      token: token || null,
      sender: deviceName,
    });
    if (created && created.id) {
      recentSentIds.add(created.id);
    }
    showToast(created.kind === 'image' ? '剪贴板图片已发送' : '剪贴板文字已发送');
  } catch (err) {
    showToast(String(err));
  }
}

async function deleteItem(id: string) {
  try {
    const res = await fetch(`${serverUrl}/api/items/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      headers: authHeaders(),
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
  } catch (err) {
    showToast(`删除失败: ${String(err)}`);
  }
}

function openLightbox(item: ClipItem) {
  if (!item.imageUrl) return;
  currentLightboxItem = item;
  lightboxImg.src = fullUrl(item.imageUrl);
  lightbox.classList.remove('hidden');
}

function closeLightbox() {
  lightbox.classList.add('hidden');
  lightboxImg.src = '';
  currentLightboxItem = null;
}

// 事件绑定
pasteSendBtn.onclick = () => void sendClipboardNow();
sendTextBtn.onclick = () => void sendText(textInput.value);

textInput.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    void sendText(textInput.value);
  }
});

fileInput.onchange = async () => {
  if (!fileInput.files) return;
  for (const file of Array.from(fileInput.files)) {
    await sendImageFile(file);
  }
  fileInput.value = '';
};

window.addEventListener('paste', async (e) => {
  const files = e.clipboardData?.files;
  if (files && files.length > 0) {
    const imgFiles = Array.from(files).filter((f) => f.type.startsWith('image/'));
    if (imgFiles.length > 0) {
      e.preventDefault();
      for (const f of imgFiles) await sendImageFile(f);
      return;
    }
  }
  if (document.activeElement !== textInput && document.activeElement?.tagName !== 'INPUT') {
    const txt = e.clipboardData?.getData('text/plain');
    if (txt && txt.trim()) {
      e.preventDefault();
      await sendText(txt);
    }
  }
});

dropZone.addEventListener('dragover', (e) => {
  e.preventDefault();
  dropZone.classList.add('dragover');
});
dropZone.addEventListener('dragleave', () => dropZone.classList.remove('dragover'));
dropZone.addEventListener('drop', async (e) => {
  e.preventDefault();
  dropZone.classList.remove('dragover');
  const files = e.dataTransfer?.files;
  if (!files) return;
  for (const f of Array.from(files)) {
    if (f.type.startsWith('image/')) await sendImageFile(f);
  }
});

autoCopyBtn.onclick = () => {
  autoCopy = !autoCopy;
  localStorage.setItem('orttp_auto_copy', autoCopy ? '1' : '0');
  syncToolbarState();
  showToast(autoCopy ? '已开启收到自动复制' : '已关闭收到自动复制');
};

pinBtn.onclick = async () => {
  alwaysOnTop = !alwaysOnTop;
  try {
    await invoke('set_always_on_top', { onTop: alwaysOnTop });
    syncToolbarState();
  } catch (err) {
    alwaysOnTop = !alwaysOnTop;
    showToast(`置顶失败: ${String(err)}`);
  }
};

settingsBtn.onclick = () => {
  settingsPanel.classList.toggle('hidden');
};

saveSettingsBtn.onclick = () => {
  serverUrl = normalizeUrl(serverUrlInput.value);
  deviceName = deviceNameInput.value.trim() || 'Windows';
  token = tokenInput.value.trim();
  localStorage.setItem('orttp_server_url', serverUrl);
  localStorage.setItem('orttp_device_name', deviceName);
  localStorage.setItem('orttp_token', token);
  void invoke('sync_tray_config', {
    serverUrl,
    token: token || null,
    sender: deviceName,
  });
  syncToolbarState();
  settingsPanel.classList.add('hidden');
  connectWS();
  showToast('设置已保存');
};

testConnBtn.onclick = async () => {
  const testUrl = normalizeUrl(serverUrlInput.value);
  const t0 = performance.now();
  try {
    const res = await fetch(`${testUrl}/api/health`);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = (await res.json()) as { version?: string; itemCount?: number };
    const ms = Math.round(performance.now() - t0);
    showToast(`连接成功 (${ms}ms) · 服务端 v${data.version || '?'} · 共 ${data.itemCount ?? 0} 条`);
  } catch (err) {
    showToast(`连接失败: ${String(err)}`);
  }
};

clearAllBtn.onclick = async () => {
  try {
    const res = await fetch(`${serverUrl}/api/items`, {
      method: 'DELETE',
      headers: authHeaders(),
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    showToast('已清空所有记录');
  } catch (err) {
    showToast(`清空失败: ${String(err)}`);
  }
};

lbCopyBtn.onclick = () => {
  if (currentLightboxItem) void copyItem(currentLightboxItem, false);
};
lbSaveBtn.onclick = () => {
  if (currentLightboxItem) void saveImageItem(currentLightboxItem);
};
lbCloseBtn.onclick = closeLightbox;
lightbox.onclick = (e) => {
  if (e.target === lightbox) closeLightbox();
};

window.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') {
    if (!lightbox.classList.contains('hidden')) {
      closeLightbox();
    } else {
      void invoke('hide_main_window');
    }
  }
});

// 托盘菜单“发送当前剪贴板”同步参数
void invoke('sync_tray_config', {
  serverUrl,
  token: token || null,
  sender: deviceName,
});

syncToolbarState();
connectWS();
window.setInterval(() => {
  if (items.length > 0) render();
}, 30000);
